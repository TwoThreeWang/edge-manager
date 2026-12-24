package scheduler

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"edge-manager/internal/store"
)

func Window(now time.Time, start, end string) (bool, string) {
	h := now.Format("15:04")
	if start < end {
		return h >= start && h < end, now.Format("2006-01-02")
	}
	if h >= start {
		return true, now.Format("2006-01-02")
	}
	if h < end {
		return true, now.AddDate(0, 0, -1).Format("2006-01-02")
	}
	return false, now.Format("2006-01-02")
}

func Probe(ctx context.Context, demo bool, s store.Site, n store.Node) error {
	if n.Disabled {
		return errors.New("节点已停用")
	}
	if demo {
		return nil
	}
	if n.IP == "" {
		return errors.New("节点 IP 缺失")
	}
	d := net.Dialer{Timeout: 5 * time.Second}
	tr := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		return d.DialContext(ctx, network, net.JoinHostPort(n.IP, "443"))
	}, DisableKeepAlives: true, TLSHandshakeTimeout: 5 * time.Second}
	defer tr.CloseIdleConnections()
	client := http.Client{Transport: tr, Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, e := http.NewRequestWithContext(ctx, "GET", "https://"+s.Domain+s.Health, nil)
	if e != nil {
		return e
	}
	req.Header.Set("Cache-Control", "no-cache, no-store")
	res, e := client.Do(req)
	if e != nil {
		return fmt.Errorf("HTTPS 探活失败: %w", e)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("探活 HTTP %d (预期 200)", res.StatusCode)
	}
	return nil
}
