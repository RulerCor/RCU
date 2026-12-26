package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/RulerCor/RCU/internal/rcu"
)

type connection struct {
	Address string `json:"address"`
	Token   string `json:"token"`
	PID     int    `json:"pid"`
}

func readConnection(home string) (connection, error) {
	var c connection
	data, e := os.ReadFile(filepath.Join(home, "connection.json"))
	if e != nil {
		return c, errors.New("CORE unavailable, start it with rcu up")
	}
	if json.Unmarshal(data, &c) != nil {
		return c, errors.New("invalid CORE connection file")
	}
	u, e := url.Parse(c.Address)
	if e != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || c.Address != "http://"+u.Host || len(c.Token) != 64 {
		return c, errors.New("invalid loopback address")
	}
	if _, e = strconv.ParseUint(u.Port(), 10, 16); e != nil {
		return c, e
	}
	return c, nil
}

var localHTTP = &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func Call(ctx context.Context, home string, q rcu.Request) (rcu.Result, error) {
	var v rcu.Result
	maxWait := 34 * time.Minute
	if q.Action == "status" || q.Action == "ticket" || q.Action == "cancel" || q.Action == "down" {
		maxWait = 20 * time.Second
	}
	err := localCall(ctx, home, "/api", q, &v, maxWait)
	return v, err
}

func Role(ctx context.Context, home string, q RoleSettings) (RoleView, error) {
	var v RoleView
	err := localCall(ctx, home, "/role", q, &v, 20*time.Second)
	if err == nil && v.Error != "" {
		err = errors.New(v.Error)
	}
	return v, err
}

func localCall(ctx context.Context, home, path string, q, v any, maxWait time.Duration) error {
	c, e := readConnection(home)
	if e != nil {
		return e
	}
	raw, e := json.Marshal(q)
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(ctx, maxWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", c.Address+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := localHTTP.Do(req)
	if err != nil {
		return fmt.Errorf("cannot reach RCU, check rcu status: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("RCU returned HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(v)
}
func Link(home string) (string, error) {
	c, e := readConnection(home)
	if e != nil {
		return "", e
	}
	v, e := Call(context.Background(), home, rcu.Request{Action: "ticket"})
	if e != nil {
		return "", e
	}
	if len(v.Notice) != 48 {
		return "", errors.New("CORE login unavailable")
	}
	return c.Address + "/#ticket=" + v.Notice, nil
}
