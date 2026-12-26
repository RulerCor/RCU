package core

import (
	"bytes"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"github.com/RulerCor/RCU/internal/rcu"
)

const organizationPath = "/rcu/organization/v1/"
const organizationLimit = 640 << 10

// The RCFRP invitation contains the public organization network only.
// Decode into a closed schema so an operator cannot publish a node bundle.
type organizationNetwork struct {
	Schema int
	Name   string
	Nodes  []struct {
		Host, Certificate string
		Port              int
	}
}

type organizationConfig struct {
	Origin   string              `json:"origin"`
	RCFRP    organizationNetwork `json:"rcfrp"`
	RCRemote string              `json:"rcremote"`
}

type organizationRecord struct {
	organizationConfig
	Token string `json:"token"`
}

func organizationFile(home string) string {
	return filepath.Join(home, "organization.json")
}

func readOrganization(home string) (organizationRecord, error) {
	var record organizationRecord
	f, err := os.Open(organizationFile(home))
	if err != nil {
		return record, err
	}
	defer f.Close()
	err = decodeNodeJSON(f, organizationLimit, &record)
	return record, err
}

func validHex(value string, size int) bool {
	if len(value) != size*2 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func (cfg *organizationConfig) validate() error {
	var err error
	cfg.Origin, err = nodeURL(cfg.Origin)
	if err != nil || len(cfg.Origin) > 300 {
		return errors.New("provide the public HTTPS origin of this RCU CORE")
	}
	switch network := cfg.RCFRP; {
	case network.Schema != 1, strings.TrimSpace(network.Name) == "", len(network.Nodes) == 0, len(network.Nodes) > 64:
		return errors.New("provide a public RCFRP organization invitation (.rcorg)")
	}
	for _, node := range cfg.RCFRP.Nodes {
		ip, err := netip.ParseAddr(node.Host)
		if err != nil || !ip.Is4() || node.Port < 1024 || node.Port > 65535 || node.Certificate == "" || len(node.Certificate) > 8192 {
			return errors.New("invalid RCFRP organization node")
		}
	}
	code := strings.TrimSpace(cfg.RCRemote)
	encoded, ok := strings.CutPrefix(code, "RCR-ORG-")
	if !ok || len(encoded) > 448 {
		return errors.New("provide a native RCRemote organization join code")
	}
	data, err := base64.RawURLEncoding.DecodeString(encoded)
	address, key, hasKey := strings.Cut(string(data), "|")
	if err != nil || !hasKey || (key != "" && !validHex(key, 16)) {
		return errors.New("invalid RCRemote organization join code")
	}
	if _, err := nodeURL(address); err != nil {
		return errors.New("RCRemote organization service needs a public HTTPS origin")
	}
	cfg.RCRemote = code
	return nil
}

// SetOrganization changes service details without changing the shared code.
// The CORE operator controls this file using the local service account.
func SetOrganization(home string, raw []byte) error {
	var cfg organizationConfig
	if err := decodeNodeJSON(bytes.NewReader(raw), organizationLimit, &cfg); err != nil {
		return errors.New("invalid organization configuration: use origin, rcfrp and rcremote")
	}
	if err := cfg.validate(); err != nil {
		return err
	}
	if err := rcu.InitHome(home); err != nil {
		return err
	}
	lock, err := rcu.TryFileLock(filepath.Join(home, "organization.lock"))
	if err != nil {
		return err
	}
	defer lock.Close()
	record, err := readOrganization(home)
	if os.IsNotExist(err) {
		record.Token = rcu.RandomHex(32)
	} else if err != nil {
		return err
	}
	record.organizationConfig = cfg
	return rcu.SaveJSON(organizationFile(home), record)
}

func OrganizationCode(home string, rotate bool) (string, error) {
	if rotate {
		lock, err := rcu.TryFileLock(filepath.Join(home, "organization.lock"))
		if err != nil {
			return "", err
		}
		defer lock.Close()
	}
	record, err := readOrganization(home)
	if err != nil {
		return "", err
	}
	if rotate {
		record.Token = rcu.RandomHex(32)
		if err := rcu.SaveJSON(organizationFile(home), record); err != nil {
			return "", err
		}
	}
	if !validHex(record.Token, 32) {
		return "", errors.New("invalid stored organization code")
	}
	text := record.Origin + "|" + record.Token
	return "RCU-ORG1-" + base64.RawURLEncoding.EncodeToString([]byte(text)), nil
}

func serveOrganization(home string, w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	product := strings.TrimPrefix(req.URL.Path, organizationPath)
	if product != "rcfrp" && product != "rcremote" {
		http.NotFound(w, req)
		return
	}
	if req.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	token, ok := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
	if !ok || !validHex(token, 32) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	record, err := readOrganization(home)
	if err != nil || subtle.ConstantTimeCompare([]byte(token), []byte(record.Token)) != 1 {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if product == "rcfrp" {
		_ = json.NewEncoder(w).Encode(record.RCFRP)
	} else {
		_ = json.NewEncoder(w).Encode(record.RCRemote)
	}
}
