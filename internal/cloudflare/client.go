package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"edge-manager/internal/store"
)

type DNSRecord struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Proxied bool   `json:"proxied"`
	TTL     int    `json:"ttl"`
}

type Client struct {
	Base   string
	Client *http.Client
}

func New() *Client {
	return &Client{"https://api.cloudflare.com/client/v4", &http.Client{Timeout: 12 * time.Second}}
}

func (c *Client) call(ctx context.Context, a store.Account, method, path string, body any, out any) error {
	var buf io.Reader
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil {
			return e
		}
		buf = bytes.NewReader(b)
	}
	r, e := http.NewRequestWithContext(ctx, method, c.Base+path, buf)
	if e != nil {
		return e
	}
	r.Header.Set("Authorization", "Bearer "+a.Token)
	r.Header.Set("Content-Type", "application/json")
	res, e := c.Client.Do(r)
	if e != nil {
		return fmt.Errorf("Cloudflare 请求失败: %w", e)
	}
	defer res.Body.Close()
	var v struct {
		Success bool            `json:"success"`
		Result  json.RawMessage `json:"result"`
		Errors  []struct {
			Code int `json:"code"`
		} `json:"errors"`
	}
	if e = json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&v); e != nil {
		return fmt.Errorf("Cloudflare HTTP %d: 响应无效", res.StatusCode)
	}
	if res.StatusCode >= 300 || !v.Success {
		code := 0
		if len(v.Errors) > 0 {
			code = v.Errors[0].Code
		}
		return fmt.Errorf("Cloudflare HTTP %d (错误 %d)", res.StatusCode, code)
	}
	if out != nil {
		return json.Unmarshal(v.Result, out)
	}
	return nil
}

func recordsPath(a store.Account) string { return "/zones/" + url.PathEscape(a.Zone) + "/dns_records" }
func (c *Client) Lookup(ctx context.Context, a store.Account, host string) (DNSRecord, error) {
	var r []DNSRecord
	e := c.call(ctx, a, "GET", recordsPath(a)+"?type=CNAME&name="+url.QueryEscape(host), nil, &r)
	if e != nil {
		return DNSRecord{}, e
	}
	for _, x := range r {
		if strings.EqualFold(x.Name, host) && x.Type == "CNAME" {
			return x, nil
		}
	}
	return DNSRecord{}, errors.New("没有找到站点现有 CNAME 记录")
}

func (c *Client) Get(ctx context.Context, a store.Account, id string) (DNSRecord, error) {
	var r DNSRecord
	e := c.call(ctx, a, "GET", recordsPath(a)+"/"+url.PathEscape(id), nil, &r)
	return r, e
}

func (c *Client) SwitchRecord(ctx context.Context, a store.Account, s store.Site, target string, proxy bool) (string, error) {
	r, e := c.Get(ctx, a, s.Record)
	if e != nil {
		return "", e
	}
	if r.Type != "CNAME" || !strings.EqualFold(r.Name, s.Domain) {
		return "", errors.New("DNS 记录与站点不匹配，停止修改")
	}
	ttl := 60
	if proxy {
		ttl = 1
	}
	if strings.EqualFold(strings.TrimSuffix(r.Content, "."), strings.TrimSuffix(target, ".")) && r.Proxied == proxy && r.TTL == ttl {
		return target, nil
	}
	var got DNSRecord
	e = c.call(ctx, a, "PATCH", recordsPath(a)+"/"+url.PathEscape(s.Record), map[string]any{"content": target, "proxied": proxy, "ttl": ttl}, &got)
	if e != nil {
		got, err := c.Get(ctx, a, s.Record)
		if err == nil && strings.EqualFold(got.Content, target) && got.Proxied == proxy && got.TTL == ttl {
			return target, nil
		}
		return "", e
	}
	if !strings.EqualFold(got.Content, target) || got.Proxied != proxy || got.TTL != ttl {
		return "", errors.New("DNS 更新结果未匹配")
	}
	return target, nil
}

func (c *Client) EnsureEdgeRecord(ctx context.Context, a store.Account, n store.Node) error {
	var records []DNSRecord
	if e := c.call(ctx, a, "GET", recordsPath(a)+"?name="+url.QueryEscape(n.Target), nil, &records); e != nil {
		return e
	}
	for _, r := range records {
		if !strings.EqualFold(r.Name, n.Target) {
			continue
		}
		if r.Type != "A" || r.Content != n.IP || r.Proxied {
			return errors.New("辅助域名已有不同的记录，请先核对 Cloudflare DNS")
		}
	}
	if len(records) > 0 {
		return nil
	}
	var got DNSRecord
	return c.call(ctx, a, "POST", recordsPath(a), map[string]any{"type": "A", "name": n.Target, "content": n.IP, "proxied": false, "ttl": 60}, &got)
}
