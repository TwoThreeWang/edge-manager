package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"edge-manager/internal/origin"
	"edge-manager/internal/security"
)

type Request struct {
	Binding   *origin.Binding `json:"binding,omitempty"`
	Duration  string          `json:"duration,omitempty"`
	View      string          `json:"view,omitempty"`
	Action    string          `json:"action"`
	Interface string          `json:"interface,omitempty"`
	PublicKey string          `json:"public_key,omitempty"`
	PSK       string          `json:"psk,omitempty"`
	Address   string          `json:"address,omitempty"`
	Config    string          `json:"config,omitempty"`
	Routes    []string        `json:"routes,omitempty"`
}

type Result struct {
	Inventory *origin.Inventory `json:"inventory,omitempty"`
	Security  *security.Data    `json:"security,omitempty"`
	Output    string            `json:"output,omitempty"`
	Services  map[string]string `json:"services,omitempty"`
	Origins   []origin.Choice   `json:"origins,omitempty"`
	Error     string            `json:"error,omitempty"`
}

type Helper struct{ client *http.Client }

func NewHelper(socket string) *Helper {
	return &Helper{&http.Client{Timeout: 75 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}}}
}

func (h *Helper) Call(ctx context.Context, v Request, out *Result) error {
	b, _ := json.Marshal(v)
	r, e := http.NewRequestWithContext(ctx, "POST", "http://host/operation", bytes.NewReader(b))
	if e != nil {
		return e
	}
	r.Header.Set("Content-Type", "application/json")
	res, e := h.client.Do(r)
	if e != nil {
		return fmt.Errorf("宿主机助手不可用: %w", e)
	}
	defer res.Body.Close()
	var vout Result
	if e = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&vout); e != nil {
		return e
	}
	if res.StatusCode != 200 {
		return errors.New(vout.Error)
	}
	if out != nil {
		*out = vout
	}
	return nil
}
