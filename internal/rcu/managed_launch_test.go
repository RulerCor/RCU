package rcu

import (
	"net"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestManagedLaunchConsumesTicketOnce(t *testing.T) {
	cmd := &exec.Cmd{}
	release, err := authorizeLaunch(cmd, "rcproxy")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)

	env := make(map[string]string)
	for _, entry := range cmd.Env {
		key, value, _ := strings.Cut(entry, "=")
		env[key] = value
	}
	address := env["RCU_LAUNCH_ADDRESS"]
	host, _, err := net.SplitHostPort(address)
	if err != nil || host != "127.0.0.1" {
		t.Fatal("managed launch must use IPv4 loopback")
	}
	ticket := env["RCU_LAUNCH_TICKET"]
	if !digestRE.MatchString(ticket) {
		t.Fatal("invalid launch ticket")
	}

	client := http.Client{Timeout: 3 * time.Second}
	for _, attempt := range []struct {
		method string
		token  string
		status int
	}{
		{http.MethodGet, ticket, http.StatusNotFound},
		{http.MethodPost, strings.Repeat("0", 64), http.StatusUnauthorized},
		{http.MethodPost, ticket, http.StatusNoContent},
		{http.MethodPost, ticket, http.StatusUnauthorized},
	} {
		req, err := http.NewRequest(attempt.method, "http://"+address+"/rcu-launch", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+attempt.token)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != attempt.status {
			t.Fatalf("%s launch request returned %d, want %d", attempt.method, resp.StatusCode, attempt.status)
		}
	}
}
