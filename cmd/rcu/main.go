// Command rcu runs the local CORE, its browser console and the CLI client.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/RulerCor/RCU/internal/core"
	"github.com/RulerCor/RCU/internal/rcu"
)

const usage = `RCU CORE · 模块管理 / Module management

rcu                           Start the local CORE and open the console
rcu up [plan.json]            Start in the background, optionally deploy
rcu serve [--browser]         Run in the foreground
rcu serve --node-listen ADDRESS --tls-cert FILE --tls-key FILE
                              Run the central CORE with an HTTPS node endpoint
rcu serve --node-config FILE   Run an ordinary node connected to CORE
rcu role [core|node]          Show or change this server's role live
                              Supply the same role flags on first configuration
rcu enroll NODE HTTPS-ORIGIN [--node-ca FILE]
                              Print a new node credential JSON on the central host
rcu unenroll NODE              Revoke an ordinary node on the central host
rcu organization set FILE      Set the RCFRP and RCRemote invitations (- for stdin)
rcu organization code|rotate   Print the current or a replacement shared organization code
rcu open | link | down        Browser, one-use sign-in link or graceful shutdown
rcu catalog | status          Available modules or managed instances
rcu install MODULE [--as ID] [key=value ...]
rcu configure ID [key=value ...] [--requires ID,ID] [--restart never|on-failure]
rcu start|stop|restart|remove|repair|upgrade ID
rcu folder|setup|show ID      Open data, launch Windows Setup or show RCFRP
rcu desktop | system-apps      Open RCRemote or Windows app settings
rcu verify [ID]               Verify managed files
rcu plan|apply FILE           Preview or apply a single or multi-host plan (- for stdin)
rcu export | rollback         Print the plan or restore the previous deployment
rcu events | logs ID          Recent CORE events or local module output
rcu refresh | reload          Discover stable releases or reload the local catalog
rcu manifest PRODUCT          Print the trusted descriptor
rcu scaffold PRODUCT OWNER/REPO VERSION MODULE PACKAGE [ENTRY] [--platform OS-ARCH]
rcu validate FILE             Check a descriptor without registering it
rcu register FILE             Trust and load a local module descriptor
rcu unregister PRODUCT        Remove an added descriptor, retain installed instances
rcu bundle DIR [MODULE ...] [--platform linux-amd64]
rcu cancel                    Cancel the active deployment
rcu hosts [add|remove ALIAS]  Manage existing SSH aliases on this host
rcu version

Options: --home DIR, --host ALIAS, --json, --offline, --packages DIR, --port N
The default loopback port is 17880. Use --port 0 to request a free port.
`

type options struct {
	home, host, local, as, requires, restart, platform string
	json, offline, browser                             bool
	port                                               int
	args                                               []string
	nodeCA                                             string
	nodes                                              core.NodeOptions
}

func parse(args []string) (options, error) {
	var o options
	fs := flag.NewFlagSet("rcu", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&o.home, "home", os.Getenv("RCU_HOME"), "")
	fs.StringVar(&o.host, "host", "", "")
	fs.StringVar(&o.platform, "platform", rcu.Platform, "")
	fs.StringVar(&o.local, "packages", os.Getenv("RCU_PACKAGES"), "")
	fs.StringVar(&o.as, "as", "", "")
	fs.StringVar(&o.requires, "requires", "*", "")
	fs.StringVar(&o.restart, "restart", "", "")
	fs.BoolVar(&o.json, "json", false, "")
	fs.BoolVar(&o.offline, "offline", false, "")
	fs.BoolVar(&o.browser, "browser", false, "")
	fs.IntVar(&o.port, "port", 17880, "")
	fs.StringVar(&o.nodes.Listen, "node-listen", "", "")
	fs.StringVar(&o.nodes.Cert, "tls-cert", "", "")
	fs.StringVar(&o.nodes.Key, "tls-key", "", "")
	fs.StringVar(&o.nodes.Config, "node-config", "", "")
	fs.StringVar(&o.nodeCA, "node-ca", "", "")
	flags := []string{}
	for n := 0; n < len(args); n++ {
		a := args[n]
		if a == "-h" || a == "--help" {
			o.args = []string{"help"}
			return o, nil
		}
		if a == "-v" || a == "--version" {
			a = "version"
		}
		if !strings.HasPrefix(a, "--") {
			o.args = append(o.args, a)
			continue
		}
		flags = append(flags, a)
		if slices.Contains([]string{"--as", "--requires", "--restart", "--home", "--host", "--packages", "--port", "--platform", "--node-listen", "--tls-cert", "--tls-key", "--node-config", "--node-ca"}, a) {
			n++
			if n >= len(args) {
				return o, fmt.Errorf("%s requires a value", a)
			}
			flags = append(flags, args[n])
		}
	}
	if err := fs.Parse(flags); err != nil {
		return o, err
	}
	var e error
	if o.home == "" {
		o.home, e = rcu.DefaultHome()
	} else {
		o.home, e = filepath.Abs(o.home)
	}
	if e != nil {
		return o, e
	}
	if o.port < 0 || o.port > 65535 {
		return o, errors.New("port out of range")
	}
	if o.local != "" {
		o.local, e = filepath.Abs(o.local)
	}
	return o, e
}
func main() {
	if e := run(os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, "RCU:", e)
		os.Exit(1)
	}
}
func run(args []string) error {
	o, e := parse(args)
	if e != nil {
		return e
	}
	noArgs := len(o.args) == 0
	if noArgs {
		o.args = []string{"serve"}
		o.browser = true
	}
	action, rest := o.args[0], o.args[1:]
	if o.host != "" && slices.Contains([]string{"up", "serve", "role", "down", "open", "link", "register", "unregister", "bridge", "logs", "hosts", "folder", "setup", "show", "desktop", "system-apps", "bundle", "validate", "manifest", "scaffold", "reload", "enroll", "unenroll"}, action) {
		return errors.New("use this command on the local host")
	}
	if o.nodeCA != "" && action != "enroll" {
		return errors.New("--node-ca requires rcu enroll")
	}
	if o.nodes != (core.NodeOptions{}) {
		if action != "serve" && action != "up" && action != "role" {
			return errors.New("role options require rcu serve, rcu up or rcu role")
		}
		for _, path := range []*string{&o.nodes.Config, &o.nodes.Cert, &o.nodes.Key} {
			if *path != "" {
				*path, e = filepath.Abs(*path)
				if e != nil {
					return e
				}
			}
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch action {
	case "help":
		fmt.Print(usage)
		return nil
	case "version":
		fmt.Println("RCU", rcu.Version, rcu.Platform)
		return nil
	case "bridge":
		return core.Bridge(o.home, os.Stdin, os.Stdout)
	case "role":
		return serverRole(ctx, o, rest)
	case "organization":
		return organization(o.home, rest)
	case "enroll":
		if len(rest) != 2 {
			return errors.New("usage: rcu enroll NODE HTTPS-ORIGIN")
		}
		var ca []byte
		if o.nodeCA != "" {
			ca, e = readConfig(o.nodeCA)
			if e != nil {
				return e
			}
			if len(ca) == 0 {
				return errors.New("empty CA certificate bundle")
			}
		}
		cfg, err := core.Enroll(o.home, rest[0], rest[1], string(ca))
		if err != nil {
			return err
		}
		return printJSON(cfg)
	case "unenroll":
		if len(rest) != 1 {
			return errors.New("usage: rcu unenroll NODE")
		}
		return core.Unenroll(o.home, rest[0])
	case "serve":
		if len(rest) != 0 {
			return errors.New("usage: rcu serve [--browser]")
		}
		if noArgs {
			if link, e := core.Link(o.home); e == nil {
				return rcu.OpenLocal(link)
			}
		}
		return core.Serve(ctx, o.home, o.local, o.offline, o.port, o.browser, o.nodes)
	case "up":
		if len(rest) > 1 {
			return errors.New("usage: rcu up [plan.json]")
		}
		var plan *rcu.Plan
		if len(rest) == 1 {
			plan, e = readPlan(rest[0])
			if e != nil {
				return e
			}
		}
		if e = startCore(ctx, o); e != nil {
			return e
		}
		if plan == nil {
			return invoke(ctx, o, rcu.Request{Action: "status"})
		}
		return invoke(ctx, o, rcu.Request{Action: "apply", Plan: plan})
	case "link", "open":
		url, e := core.Link(o.home)
		if e != nil {
			return e
		}
		if action == "open" {
			return rcu.OpenLocal(url)
		}
		fmt.Println(url)
		return nil
	case "bundle":
		if len(rest) < 1 {
			return errors.New("usage: rcu bundle DIR [MODULE ...] [--platform linux-amd64]")
		}
		source := rcu.Packages{Home: o.home, Local: o.local, Offline: o.offline}
		if !o.json {
			last := ""
			source.Progress = func(p rcu.Progress) {
				if p.ID != last {
					fmt.Fprintln(os.Stderr, p.ID)
					last = p.ID
				}
			}
		}
		plan, e := source.Bundle(ctx, rest[0], o.platform, rest[1:])
		if e != nil {
			return e
		}
		if o.json {
			return printJSON(plan)
		}
		fmt.Printf("%s · %d modules · %s\n", o.platform, len(plan.Modules), rest[0])
		return nil
	case "scaffold":
		if len(rest) < 5 || len(rest) > 6 {
			return errors.New("usage: rcu scaffold PRODUCT OWNER/REPO VERSION MODULE PACKAGE [ENTRY]")
		}
		entry := ""
		if len(rest) == 6 {
			entry = rest[5]
		}
		m, e := rcu.Scaffold(rest[0], rest[1], rest[2], rest[3], o.platform, rest[4], entry)
		if e != nil {
			return e
		}
		return printJSON(m)
	case "manifest":
		if len(rest) != 1 {
			return errors.New("usage: rcu manifest PRODUCT")
		}
		m, e := rcu.Descriptor(o.home, rest[0])
		if e != nil {
			return e
		}
		return printJSON(m)
	case "validate":
		if len(rest) != 1 {
			return errors.New("usage: rcu validate FILE")
		}
		b, e := readConfig(rest[0])
		if e != nil {
			return e
		}
		m, e := rcu.ValidateManifest(o.home, b)
		if e != nil {
			return e
		}
		if o.json {
			return printJSON(m)
		}
		fmt.Println(m.Product, m.Version, "OK")
		return nil
	case "unregister":
		if len(rest) != 1 {
			return errors.New("usage: rcu unregister PRODUCT")
		}
		if e := rcu.Unregister(o.home, rest[0]); e != nil {
			return e
		}
		if _, e = core.Call(ctx, o.home, rcu.Request{Action: "status"}); e == nil {
			return invoke(ctx, o, rcu.Request{Action: "reload"})
		}
		fmt.Println("Removed from catalog.")
		return nil
	case "register":
		if len(rest) != 1 {
			return errors.New("usage: rcu register FILE")
		}
		b, e := readConfig(rest[0])
		if e != nil {
			return e
		}
		if e = rcu.InitHome(o.home); e != nil {
			return e
		}
		if e = rcu.Register(o.home, b); e != nil {
			return e
		}
		if _, e = core.Call(ctx, o.home, rcu.Request{Action: "status"}); e == nil {
			return invoke(ctx, o, rcu.Request{Action: "reload"})
		}
		fmt.Println("Registered. Start CORE with rcu up.")
		return nil
	case "hosts":
		if e = rcu.InitHome(o.home); e != nil {
			return e
		}
		if len(rest) == 2 {
			return core.EditHosts(o.home, rest[0], rest[1])
		}
		if len(rest) != 0 {
			return errors.New("usage: rcu hosts [add|remove ALIAS]")
		}
		list, e := core.Hosts(o.home)
		if e != nil {
			return e
		}
		if o.json {
			return printJSON(list)
		}
		for _, n := range list {
			fmt.Println(n)
		}
		return nil
	case "logs":
		if len(rest) != 1 || !rcu.ValidID(rest[0]) {
			return errors.New("usage: rcu logs ID")
		}
		f, e := os.Open(filepath.Join(o.home, "logs", rest[0]+".log"))
		if e != nil {
			return e
		}
		defer f.Close()
		if st, err := f.Stat(); err == nil && st.Size() > 64<<10 {
			_, _ = f.Seek(-(64 << 10), io.SeekEnd)
		}
		_, e = io.Copy(os.Stdout, io.LimitReader(f, 64<<10))
		return e
	}
	q := rcu.Request{Action: action}
	switch action {
	case "status", "catalog", "events", "down", "desktop", "system-apps", "verify", "refresh", "reload", "rollback", "export", "cancel":
		if action == "verify" && len(rest) == 1 {
			q.ID = rest[0]
		} else if len(rest) != 0 {
			return fmt.Errorf("unexpected arguments to %s", action)
		}
		if action == "catalog" || action == "events" {
			q.Action = "status"
		}
	case "apply", "plan":
		if len(rest) != 1 {
			return fmt.Errorf("usage: rcu %s FILE", action)
		}
		q.Plan, e = readPlan(rest[0])
		if e != nil {
			return e
		}
	case "install", "configure":
		if len(rest) < 1 {
			return fmt.Errorf("usage: rcu %s ID [key=value ...]", action)
		}
		q.ID = rest[0]
		if action == "install" {
			q.Module = q.ID
			if o.as != "" {
				q.ID = o.as
			}
		}
		q.Settings = map[string]string{}
		for _, pair := range rest[1:] {
			key, v, ok := strings.Cut(pair, "=")
			if !ok || key == "" {
				return fmt.Errorf("expected key=value for %s", pair)
			}
			if _, dup := q.Settings[key]; dup {
				return fmt.Errorf("duplicate setting %s", key)
			}
			q.Settings[key] = v
		}
		if o.requires != "*" {
			names := []string{}
			if o.requires != "" {
				names = strings.Split(o.requires, ",")
			}
			q.Requires = &names
		}
		q.Restart = o.restart
	case "start", "stop", "restart", "remove", "repair", "upgrade", "folder", "setup", "show":
		if len(rest) != 1 {
			return fmt.Errorf("usage: rcu %s ID", action)
		}
		if action == "show" {
			q.Action = "open"
		}
		q.ID = rest[0]
	default:
		return fmt.Errorf("unknown command %s, see rcu help", action)
	}
	return invoke(ctx, o, q)
}

func readConfig(path string) ([]byte, error) {
	var f io.Reader = os.Stdin
	if path != "-" {
		file, e := os.Open(path)
		if e != nil {
			return nil, e
		}
		defer file.Close()
		f = file
	}
	return io.ReadAll(io.LimitReader(f, (1<<20)+1))
}

func organization(home string, args []string) error {
	if len(args) == 2 && args[0] == "set" {
		raw, err := readConfig(args[1])
		if err != nil {
			return err
		}
		return core.SetOrganization(home, raw)
	}
	if len(args) == 1 && (args[0] == "code" || args[0] == "rotate") {
		code, err := core.OrganizationCode(home, args[0] == "rotate")
		if err != nil {
			return err
		}
		fmt.Println(code)
		return nil
	}
	return errors.New("usage: rcu organization set FILE | code | rotate")
}
func readPlan(name string) (*rcu.Plan, error) {
	b, e := readConfig(name)
	if e != nil {
		return nil, e
	}
	p, e := rcu.DecodePlan(b)
	return &p, e
}

func serverRole(ctx context.Context, o options, args []string) error {
	var q core.RoleSettings
	hasEndpoint := o.nodes.Listen != "" || o.nodes.Cert != "" || o.nodes.Key != ""
	switch {
	case len(args) == 0 && o.nodes == (core.NodeOptions{}):
	case len(args) == 1 && args[0] == "core" && o.nodes.Config == "":
		q.Mode = "core"
		if hasEndpoint {
			q.Core = &core.CoreEndpoint{Listen: o.nodes.Listen, Cert: o.nodes.Cert, Key: o.nodes.Key}
		}
	case len(args) == 1 && args[0] == "node" && !hasEndpoint:
		q.Mode = "node"
		if o.nodes.Config != "" {
			var err error
			q.Node, err = core.ReadNodeConfig(o.nodes.Config)
			if err != nil {
				return err
			}
		}
	default:
		return errors.New("usage: rcu role [core|node]")
	}
	v, err := core.Role(ctx, o.home, q)
	if err != nil {
		return err
	}
	if o.json {
		return printJSON(v)
	}
	if v.Mode == "node" {
		fmt.Println("RCU node", v.Name, v.CoreURL)
	} else if v.Core != nil && v.Core.Listen != "" {
		fmt.Println("RCU CORE", v.Core.Listen)
	} else {
		fmt.Println("RCU CORE")
	}
	return nil
}

func startCore(ctx context.Context, o options) error {
	if status, e := core.Call(ctx, o.home, rcu.Request{Action: "status"}); e == nil && status.Status != nil {
		if o.nodes != (core.NodeOptions{}) {
			return errors.New("RCU already running, use rcu role to change its role")
		}
		if o.offline && !status.Status.Offline {
			return errors.New("existing CORE is online, restart it with --offline")
		}
		if o.browser {
			link, e := core.Link(o.home)
			if e != nil {
				return e
			}
			return rcu.OpenLocal(link)
		}
		return nil
	}
	if e := rcu.InitHome(o.home); e != nil {
		return e
	}
	path, e := os.Executable()
	if e != nil {
		return e
	}
	args := []string{"serve", "--home", o.home, "--port", strconv.Itoa(o.port)}
	if o.nodes.Listen != "" || o.nodes.Cert != "" || o.nodes.Key != "" {
		args = append(args, "--node-listen", o.nodes.Listen, "--tls-cert", o.nodes.Cert, "--tls-key", o.nodes.Key)
	}
	if o.nodes.Config != "" {
		args = append(args, "--node-config", o.nodes.Config)
	}
	if o.offline {
		args = append(args, "--offline")
	}
	if o.local != "" {
		args = append(args, "--packages", o.local)
	}
	if o.browser {
		args = append(args, "--browser")
	}
	file := filepath.Join(o.home, "logs", "core.log")
	f, e := os.OpenFile(file, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	cmd := exec.Command(path, args...)
	cmd.Stdout = f
	cmd.Stderr = f
	cmd.Dir = o.home
	rcu.Detach(cmd)
	if e = cmd.Start(); e != nil {
		return e
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
			return fmt.Errorf("CORE exited, see %s", file)
		case <-time.After(150 * time.Millisecond):
		}
		if v, e := core.Call(ctx, o.home, rcu.Request{Action: "status"}); e == nil && v.Status != nil && v.Status.Progress == nil {
			return nil
		}
	}
	return fmt.Errorf("CORE not ready, see %s", file)
}
func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func printSpecs(w io.Writer, specs []rcu.Spec) {
	for _, spec := range specs {
		b, _ := json.Marshal(spec.Settings)
		fmt.Fprintf(w, "%s\t%s\tenabled=%t\t%s\t%s\n", spec.ID, spec.Module, spec.Enabled, spec.Restart, b)
	}
}

func invoke(ctx context.Context, o options, q rcu.Request) error {
	q.Target = o.host
	result, e := core.Call(ctx, o.home, q)
	if e != nil {
		if o.args[0] == "catalog" && o.host == "" {
			list, err := rcu.Available(o.home)
			if err != nil {
				return err
			}
			result = rcu.Result{Status: &rcu.Snapshot{Catalog: list}}
		} else {
			return e
		}
	}
	if q.Action == "down" && result.Error == "" {
		for n := 0; n < 600; n++ {
			if _, e := os.Stat(filepath.Join(o.home, "connection.json")); os.IsNotExist(e) {
				result.Notice = "stopped"
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if result.Notice != "stopped" {
			return errors.New("shutdown still pending")
		}
	}
	if result.Plan != nil {
		return printJSON(result.Plan)
	}
	if o.json {
		if e := printJSON(result); e != nil {
			return e
		}
	} else {
		w := tabwriter.NewWriter(os.Stdout, 0, 4, 3, ' ', 0)
		if v := result.Status; v != nil {
			switch o.args[0] {
			case "catalog":
				for _, r := range v.Catalog {
					fmt.Fprintln(w, r.ID+"\t"+r.Version+"\t"+r.Product+" · "+r.EN)
				}
			case "events":
				for _, ev := range v.Events {
					fmt.Fprintln(w, ev.Time.Local().Format("01-02 15:04:05")+"\t"+ev.ID+"\t"+ev.Action+"\t"+ev.Message)
				}
			default:
				product := "RCU CORE"
				if v.Mode == "node" {
					product = "RCU node"
				}
				fmt.Printf("%s %s   %s   revision %d   %s\n", product, v.Version, v.Platform, v.Revision, v.Home)
				for _, name := range v.Hosts {
					if online, native := v.Nodes[name]; native {
						state := "offline"
						if online {
							state = "online"
						}
						fmt.Fprintf(w, "Node %s\t%s\n", name, state)
					}
				}
				if v.Progress != nil {
					fmt.Println(v.Progress.ID, v.Progress.Stage, v.Progress.Done, v.Progress.Total)
				}
				fmt.Fprintln(w, "ID\tMODULE\tVERSION\tSTATE\tPID\tDETAIL")
				for _, i := range v.Instances {
					fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%d\t%s%s\n", i.ID, i.Module, i.Version, i.State, i.PID, i.Console, i.Problem)
				}
			}
		} else {
			for n, h := range result.Hosts {
				fmt.Fprintf(w, "[%s]\t%s\t%s\n", h.Host, h.Platform, h.Stage)
				for _, c := range h.Changes {
					fmt.Fprintln(w, c.ID+"\t"+c.Action+"\t"+c.Version)
				}
				if len(h.Dependants) > 0 {
					fmt.Fprintln(w, "Dependent instances will restart: "+strings.Join(h.Dependants, ", "))
				}
				if q.Action == "plan" && result.Preview != nil && n < len(result.Preview.Hosts) {
					printSpecs(w, result.Preview.Hosts[n].Modules)
				}
			}
			for _, c := range result.Changes {
				fmt.Fprintln(w, c.ID+"\t"+c.Action+"\t"+c.Version)
			}
			if len(result.Dependants) != 0 {
				fmt.Fprintln(w, "Dependent instances will restart: "+strings.Join(result.Dependants, ", "))
			}
			if result.Preview != nil {
				printSpecs(w, result.Preview.Modules)
			}
			if result.Notice != "" {
				fmt.Fprintln(w, result.Notice)
			} else if len(result.Changes) == 0 && result.Error == "" {
				fmt.Fprintln(w, "OK")
			}
		}
		w.Flush()
	}
	if result.Error != "" {
		return errors.New(result.Error)
	}
	return nil
}
