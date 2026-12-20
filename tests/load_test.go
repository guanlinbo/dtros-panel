//go:build integration

package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/nodes"
	"dtros.panel/backend/internal/plan"
	"dtros.panel/backend/internal/subscription"
)

// 固定目标为进程内测试服务，保留真实鉴权、限流、事务与日志。对同一订阅施压以观察锁竞争。
func TestLocalLoad(t *testing.T) {
	if os.Getenv("DTROS_LOAD") != "1" {
		t.Skip("make load")
	}
	c := setup(t)
	ctx := t.Context()
	admin, next := c.owner(t)
	user, _ := c.member(t, "load@example.test")
	n := decode[nodes.Created](t, c.call(t, "POST", "admin/nodes", admin, body{"name": "load", "region": "JP", "endpoint": "load.example.test:443", "multiplier_bps": 10000, "otp": next()}, 200))
	group := decode[struct{ ID auth.ID }](t, c.call(t, "POST", "admin/node-groups", admin, body{"name": "load", "otp": next()}, 200))
	c.call(t, "POST", "admin/node-groups/"+group.ID.String()+"/members", admin, body{"node_id": n.ID, "action": "add", "otp": next()}, 200)
	v := decode[plan.Published](t, c.call(t, "POST", "admin/plans", admin, body{"name": "Load", "period": "trial", "period_count": 7, "price": "0", "currency": "USD", "quota_bytes": "100000", "device_limit": 1, "rate_bps": "0", "reset_rule": "none", "group_ids": []auth.ID{group.ID}, "otp": next()}, 200))
	c.call(t, "PATCH", "admin/plans/"+v.PlanID.String(), admin, body{"public": true, "sort_weight": 0, "stock": nil, "otp": next()}, 200)
	c.callWith(t, nodeHeader(n.Token), "POST", "node/heartbeat", "", body{"load_bps": 0, "connections": 0}, 200)
	id, err := c.subs.Trial(ctx, user, v.VersionID)
	requireOK(t, err)
	key, err := c.subs.Key(ctx, user, id, true)
	requireOK(t, err)
	srv := httptest.NewServer(c.handler)
	defer srv.Close()
	client := srv.Client()
	client.Timeout = 12 * time.Second
	const requests = 56
	start := time.Now().UTC()
	for _, work := range []string{"feed", "traffic"} {
		batch := make([]*http.Request, requests)
		for i := range requests {
			var r *http.Request
			if work == "feed" {
				r, err = http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/v1/subscription/feed?format=json", nil)
				requireOK(t, err)
				r.Header.Set("X-Subscription-Key", key)
				r.Header.Set("X-Device-ID", "load-device-00001")
			} else {
				report := traffic(id, n.ID, int64(i), int64(i+1)*100, start.Add(time.Duration(i)*time.Microsecond))
				payload, e := json.Marshal(body{"reports": []nodes.Report{report}})
				requireOK(t, e)
				r, err = http.NewRequestWithContext(ctx, "POST", srv.URL+"/api/v1/node/traffic", bytes.NewReader(payload))
				requireOK(t, err)
				r.Header = nodeHeader(n.Token)
				r.Header.Set("Content-Type", "application/json")
			}
			batch[i] = r
		}
		measure(t, work, client, batch)
	}
	var devices, success, used int
	requireOK(t, c.pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM devices),(SELECT count(*) FROM subscription_access WHERE success),used_bytes FROM traffic_periods WHERE subscription_id=$1", id).Scan(&devices, &success, &used))
	if devices != 1 || success != requests || used != requests*100 {
		t.Fatalf("devices=%d success=%d bytes=%d", devices, success, used)
	}
}

func measure(t *testing.T, name string, client *http.Client, batch []*http.Request) {
	t.Helper()
	const concurrency = 8
	d := make([]time.Duration, len(batch))
	errs := make([]error, len(batch))
	var wg sync.WaitGroup
	start := time.Now()
	for worker := range concurrency {
		wg.Go(func() {
			for i := worker; i < len(batch); i += concurrency {
				at := time.Now()
				errs[i] = checkResponse(client, batch[i], name)
				d[i] = time.Since(at)
			}
		})
	}
	wg.Wait()
	elapsed := time.Since(start)
	for i, e := range errs {
		if e != nil {
			t.Fatalf("%s[%d] %v", name, i, e)
		}
	}
	slices.Sort(d)
	quantile := func(p int) time.Duration { return d[(p*len(d)+99)/100-1].Round(time.Microsecond) }
	t.Logf("%s requests=%d concurrency=%d requests/s=%.1f p50=%s p95=%s p99=%s", name, len(batch), concurrency, float64(len(batch))/elapsed.Seconds(), quantile(50), quantile(95), quantile(99))
}

func checkResponse(client *http.Client, r *http.Request, name string) error {
	resp, err := client.Do(r)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	var result struct{ Data json.RawMessage }
	if err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
		return err
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	if name == "feed" {
		var feed subscription.Feed
		if json.Unmarshal(result.Data, &feed) != nil || len(feed.Nodes) != 1 || feed.Credential == "" {
			return fmt.Errorf("invalid feed")
		}
	} else {
		var out []nodes.Outcome
		if json.Unmarshal(result.Data, &out) != nil || len(out) != 1 || (out[0].Status != "settled" && out[0].Status != "buffered") {
			return fmt.Errorf("invalid settlement")
		}
	}
	return nil
}
