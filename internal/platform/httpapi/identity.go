package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"dtros.panel/backend/internal/auth"
)

type IdentityAPI struct {
	External     auth.External
	TrustProxy   bool
	SecureCookie bool
}

type access int

const (
	public access = iota
	user
	administrator
)

type call struct {
	actor   auth.Actor
	client  auth.Client
	request string
	cursor  auth.ID
	status  string
	http    *http.Request
}

func failure(w http.ResponseWriter, err error) {
	var pg *pgconn.PgError
	var maxBytes *http.MaxBytesError
	var reason interface{ Reason() string }
	switch {
	case errors.As(err, &maxBytes):
		reply(w, 413, "too_large")
	case errors.Is(err, auth.NotFound):
		reply(w, 404, string(auth.NotFound))
	case errors.Is(err, auth.Invalid):
		reply(w, 400, string(auth.Invalid))
	case errors.Is(err, auth.Denied), errors.Is(err, pgx.ErrNoRows):
		reply(w, 401, string(auth.Denied))
	case errors.Is(err, auth.Forbidden):
		reply(w, 403, string(auth.Forbidden))
	case errors.Is(err, auth.Limited):
		w.Header().Set("Retry-After", "60")
		reply(w, 429, string(auth.Limited))
	case errors.As(err, &reason):
		// 可向用户说明原因的冲突（例如兑换码已过期），以具体原因作为错误码。
		reply(w, 409, reason.Reason())
	case errors.Is(err, auth.Conflict), errors.As(err, &pg) && (pg.Code == "23505" || pg.Code == "23503"):
		reply(w, 409, string(auth.Conflict))
	case errors.Is(err, auth.Unavailable), errors.Is(err, context.DeadlineExceeded):
		reply(w, 503, string(auth.Unavailable))
	default:
		reply(w, 500, "internal_error")
	}
}

func (api IdentityAPI) prepare(ctx context.Context, r *http.Request, level access) (call, error) {
	var x call
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return x, auth.Invalid
	}
	if api.TrustProxy {
		ip = r.Header.Get("X-Real-IP")
	}
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return x, auth.Invalid
	}
	x.client.IP = addr.Unmap()
	s := api.External.Auth
	if err = s.Limit(ctx, "source", x.client.IP.String(), 120); err != nil {
		return x, err
	}
	if level != public {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			return x, auth.Denied
		}
		x.actor, err = s.Authorize(ctx, token, level == administrator)
		if err != nil {
			return x, err
		}
		if r.Method != http.MethodGet {
			if err = s.Limit(ctx, "sensitive", x.actor.ID.String(), 12); err != nil {
				return x, err
			}
		}
	} else if strings.HasSuffix(r.URL.Path, "/code") {
		if err = s.Limit(ctx, "mail-source", x.client.IP.String(), 8); err != nil {
			return x, err
		}
	}
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		if err = x.cursor.Scan(raw); err != nil {
			return x, auth.Invalid
		}
	}
	x.status = r.URL.Query().Get("status")
	x.http = r
	return x, nil
}

type empty struct{}

func endpoint[T any](api IdentityAPI, level access, apply func(context.Context, call, T) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		x, err := api.prepare(ctx, r, level)
		if err != nil {
			failure(w, err)
			return
		}
		if browserMode(r) && r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			failure(w, auth.Forbidden)
			return
		}
		x.request = w.Header().Get("X-Request-ID")
		var body T
		_, bodyless := any(body).(empty)
		if !bodyless {
			typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if typ != "application/json" {
				reply(w, 415, "json_required")
				return
			}
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536))
			dec.DisallowUnknownFields()
			if err = dec.Decode(&body); err == nil {
				if tail := dec.Decode(new(any)); tail != io.EOF {
					err = tail
					if err == nil {
						err = auth.Invalid
					}
				}
			}
			if err != nil {
				var tooLarge *http.MaxBytesError
				if errors.As(err, &tooLarge) {
					failure(w, err)
				} else {
					failure(w, auth.Invalid)
				}
				return
			}
		} else if r.ContentLength != 0 {
			failure(w, auth.Invalid)
			return
		}
		data, err := apply(ctx, x, body)
		if err != nil {
			failure(w, err)
			return
		}
		data = api.browserResponse(w, r, data)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			Code      string `json:"code"`
			RequestID string `json:"request_id"`
			Data      any    `json:"data"`
		}{"ok", x.request, data})
	}
}
