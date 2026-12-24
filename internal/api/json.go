package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

func Send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func Fail(w http.ResponseWriter, e error) { Send(w, 400, map[string]string{"error": e.Error()}) }
func Decode(r *http.Request, v any) error {
	defer r.Body.Close()
	const maxBody = 2 << 20
	b, e := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if e != nil {
		return e
	}
	if len(b) > maxBody {
		return errors.New("请求内容过大")
	}
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.DisallowUnknownFields()
	if e = d.Decode(v); e != nil {
		return e
	}
	if e = d.Decode(new(any)); e != io.EOF {
		return errors.New("请求必须只包含一个 JSON 对象")
	}
	return nil
}
