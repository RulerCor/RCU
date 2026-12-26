package rcu

import (
	"crypto/subtle"
	"net"
	"net/http"
	"os/exec"
	"sync/atomic"
	"time"
)

// Server packages accept their grant from the RCU process that starts them.
// The loopback listener exists only during startup.
func authorizeLaunch(cmd *exec.Cmd, driver string) (func(), error) {
	switch driver {
	case "rcfrp-org", "rcfrp-relay", "rcproxy", "rcproxy-node", "rcremote-hub", "rcremote-relay":
	default:
		return func() {}, nil
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	ticket := RandomHex(32)
	var used atomic.Bool
	server := &http.Server{
		ReadHeaderTimeout: 2 * time.Second,
		ReadTimeout:       3 * time.Second,
		WriteTimeout:      3 * time.Second,
		MaxHeaderBytes:    2048,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/rcu-launch" {
				http.NotFound(w, r)
				return
			}
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+ticket)) != 1 ||
				!used.CompareAndSwap(false, true) {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}),
	}
	go func() { _ = server.Serve(ln) }()
	cmd.Env = append(cmd.Env, "RCU_LAUNCH_ADDRESS="+ln.Addr().String(), "RCU_LAUNCH_TICKET="+ticket)
	closeServer := func() {
		_ = ln.Close()
		_ = server.Close()
	}
	timer := time.AfterFunc(12*time.Second, closeServer)
	return func() {
		timer.Stop()
		closeServer()
	}, nil
}
