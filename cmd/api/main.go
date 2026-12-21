package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/billing"
	"dtros.panel/backend/internal/nodes"
	"dtros.panel/backend/internal/notify"
	"dtros.panel/backend/internal/plan"
	"dtros.panel/backend/internal/platform/google"
	"dtros.panel/backend/internal/platform/keys"
	"dtros.panel/backend/internal/platform/queue"
	"dtros.panel/backend/internal/platform/storage"
	"dtros.panel/backend/internal/portal"
	"dtros.panel/backend/internal/promotion"
	"dtros.panel/backend/internal/redeem"
	"dtros.panel/backend/internal/report"
	"dtros.panel/backend/internal/subscription"
	"dtros.panel/backend/internal/support"

	"dtros.panel/backend/internal/platform/cache"
	"dtros.panel/backend/internal/platform/config"
	"dtros.panel/backend/internal/platform/database"
	"dtros.panel/backend/internal/platform/diagnostics"
	"dtros.panel/backend/internal/platform/httpapi"
	"dtros.panel/backend/internal/platform/observability"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("api stopped", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	c, err := config.Load()
	if err != nil {
		return err
	}
	pool, err := database.Open(ctx, c)
	if err != nil {
		return err
	}
	defer pool.Close()
	if c.ValkeyAddr != "" {
		client, err := cache.Connect(ctx, c.ValkeyAddr)
		if err != nil {
			log.Warn("cache unavailable, bypassing")
		} else {
			defer client.Close()
		}
	}
	tp, err := observability.Provider(ctx, "dtros-api", c.Tracing)
	if err != nil {
		return errors.New("cannot initialize tracing")
	}
	defer func() {
		drain, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		_ = tp.Shutdown(drain)
	}()
	ring, err := keys.Parse(c.AuthKeys)
	if err != nil {
		return err
	}
	outbox, err := queue.NewOutbox(pool, ring)
	if err != nil {
		return err
	}
	provider, err := google.New(c)
	if err != nil {
		return err
	}
	passkeys, err := webauthn.New(&webauthn.Config{RPID: c.RPID, RPDisplayName: "DTROS Panel", RPOrigins: []string{c.Origin}, AuthenticatorSelection: protocol.AuthenticatorSelection{UserVerification: protocol.VerificationRequired}})
	if err != nil {
		return err
	}
	service := auth.New(pool, auth.Options{Keys: ring, Mailer: outbox, Review: c.Review, RequireInvite: c.RequireInvite})
	identity := httpapi.IdentityAPI{SecureCookie: strings.HasPrefix(c.Origin, "https://"), TrustProxy: c.TrustProxy, External: auth.External{Auth: service, Passkeys: passkeys}}
	if provider != nil {
		identity.External.Google = provider
	}
	secrets, err := billing.ParseSecrets(c.PaymentSecrets)
	if err != nil {
		return err
	}
	subs := subscription.New(pool).WithImports(ring).WithCredential(func(key auth.ID) string { return nodes.Credential(ring, key) })
	commerce := httpapi.CommerceAPI{Identity: identity, Plans: plan.New(pool, service), Subscriptions: subs}
	promo := promotion.New(pool, service, ring, promotion.Options{FirstBps: c.CommissionFirstBps, RenewBps: c.CommissionRenewBps, HoldHours: c.CommissionHoldHours})
	payments := httpapi.BillingAPI{Identity: identity, Billing: billing.New(pool, service, billing.Options{Secrets: secrets, Rewards: promo, PayMinutes: c.PayWindowMinutes, MaxDeposit: c.MaxDeposit})}
	fleet := httpapi.NodeAPI{Identity: identity, Nodes: nodes.New(pool, service, ring, nodes.Options{TokenDays: c.NodeTokenDays, OfflineSeconds: c.NodeOfflineSeconds}), Subscriptions: subs, Origin: c.Origin, Dist: c.NodeDist}
	var store storage.Store
	if c.AttachmentDir != "" {
		local, err := storage.NewLocal(c.AttachmentDir)
		if err != nil {
			return err
		}
		store = local
	}
	help := httpapi.SupportAPI{Identity: identity, Support: support.New(pool, service, store), Notify: notify.New(pool, service, nil)}
	h := httpapi.New(log, tp.Tracer("api"), database.Ready(pool), identity, httpapi.PortalAPI{Identity: identity, Portal: portal.New(pool, service, provider != nil)}, commerce, payments, fleet, httpapi.PromotionAPI{Identity: identity, Promotion: promo, Redeem: redeem.New(pool, service)}, help,
		httpapi.ReportAPI{Identity: identity, Reports: report.New(pool, service)})
	srv := &http.Server{Addr: c.Address, Handler: h, ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32768}
	stopDiagnostics, err := diagnostics.Start(log, c.PprofAddress)
	if err != nil {
		return err
	}
	defer func() { _ = stopDiagnostics(context.Background()) }()
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	log.Info("api starting", "address", c.Address)
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
		drain, cancel := context.WithTimeout(context.Background(), 18*time.Second)
		defer cancel()
		return srv.Shutdown(drain)
	}
}
