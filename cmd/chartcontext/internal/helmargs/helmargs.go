// Package helmargs parses install/upgrade command lines written like helm's: the CLI's own
// flags are consumed, value and chart-download flags are handled by the CLI, and every other
// flag is forwarded to helm untouched.
package helmargs

import (
	"fmt"
	"strconv"
	"strings"
)

// Where a flag goes.
type dest int

const (
	own      dest = iota // a chartcontext flag
	consumed             // a helm flag the CLI handles itself (values, chart download)
	read                 // read by the CLI and also forwarded to helm
	forward              // forwarded untouched
)

type spec struct {
	value bool // takes a value ("--flag value" or "--flag=value")
	dest  dest
	deps  bool // also forwarded to dependency installs
}

// Flags whose names aren't listed are forwarded as given; without "=" they are taken as booleans.
var specs = map[string]spec{
	// chartcontext
	"rancher-url": {true, own, false}, "cluster": {true, own, false}, "facts": {true, own, false},
	"helm-bin": {true, own, false}, "dependency": {true, own, false}, "preserve": {true, own, false},
	"strict": {false, own, false}, "rancher-source": {false, own, false}, "skip-dependencies": {false, own, false},
	"no-record": {false, own, false}, "dry-run-cli": {false, own, false}, "keep-release-name": {false, own, false},
	"enable-windows-rules": {false, own, false}, "block-on-version-mismatch": {false, own, false},
	"help": {false, own, false},

	// values: merged by the CLI, which passes helm one resolved file
	"values": {true, consumed, false}, "set": {true, consumed, false}, "set-string": {true, consumed, false},
	"set-file": {true, consumed, false}, "set-json": {true, consumed, false}, "set-literal": {true, consumed, false},
	"reuse-values": {false, consumed, false}, "reset-values": {false, consumed, false},
	"reset-then-reuse-values": {false, consumed, false},

	// chart download: used for helm pull; the chart is then installed from a local file
	"version": {true, consumed, false}, "repo": {true, consumed, false}, "username": {true, consumed, false},
	"password": {true, consumed, false}, "ca-file": {true, consumed, false}, "cert-file": {true, consumed, false},
	"key-file": {true, consumed, false}, "keyring": {true, consumed, false}, "devel": {false, consumed, false},
	"verify": {false, consumed, false}, "insecure-skip-tls-verify": {false, consumed, false},
	"plain-http": {false, consumed, false}, "pass-credentials": {false, consumed, false},

	// connection: read for facts and forwarded to every helm call
	"namespace": {true, read, true}, "kube-context": {true, read, true}, "kubeconfig": {true, read, true},
	"kube-apiserver": {true, forward, true}, "kube-as-user": {true, forward, true}, "kube-as-group": {true, forward, true},
	"kube-ca-file": {true, forward, true}, "kube-tls-server-name": {true, forward, true}, "kube-token": {true, forward, true},
	"kube-insecure-skip-tls-verify": {false, forward, true}, "burst-limit": {true, forward, true}, "qps": {true, forward, true},
	"registry-config": {true, forward, true}, "repository-cache": {true, forward, true}, "repository-config": {true, forward, true},
	"content-cache": {true, forward, true},

	// install/upgrade behavior also applied to dependencies
	"create-namespace": {false, forward, true}, "timeout": {true, forward, true}, "wait-for-jobs": {false, forward, true},
	"wait": {false, forward, true}, "dry-run": {false, forward, true}, "debug": {false, forward, true},

	// main release only
	"install": {false, read, false}, "description": {true, forward, false}, "history-max": {true, forward, false},
	"post-renderer": {true, forward, false}, "post-renderer-args": {true, forward, false}, "name-template": {true, forward, false},
	"labels": {true, forward, false}, "output": {true, forward, false},

	// helm template (Argo CD passes the cluster's version and APIs)
	"kube-version": {true, forward, true}, "api-versions": {true, forward, true}, "show-only": {true, forward, false},
	"output-dir": {true, forward, false}, "include-crds": {false, forward, true}, "validate": {false, forward, true},
	"skip-tests": {false, forward, true}, "is-upgrade": {false, forward, false},
}

var shorts = map[string]string{"n": "namespace", "f": "values", "o": "output", "g": "generate-name", "h": "help", "a": "api-versions", "s": "show-only"}

// Args is a parsed command line.
type Args struct {
	Positionals []string
	// Forward goes to the main helm install/upgrade, ForwardDeps to dependency installs, Conn to
	// every other helm call (get values/metadata). None of them carries --namespace: callers set it.
	Forward, ForwardDeps, Conn []string
	flags                      map[string][]string // own, consumed and read flags by long name
}

// connection flags, valid for every helm command.
var conn = map[string]bool{
	"kube-context": true, "kubeconfig": true, "kube-apiserver": true, "kube-as-user": true, "kube-as-group": true,
	"kube-ca-file": true, "kube-tls-server-name": true, "kube-token": true, "kube-insecure-skip-tls-verify": true,
	"burst-limit": true, "qps": true, "registry-config": true, "repository-cache": true, "repository-config": true,
	"content-cache": true,
}

// Parse splits args. Everything after "--" is forwarded to helm verbatim.
func Parse(args []string) (*Args, error) {
	a := &Args{flags: map[string][]string{}}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			a.Forward = append(a.Forward, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			a.Positionals = append(a.Positionals, arg)
			continue
		}
		name, val, hasVal := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if !strings.HasPrefix(arg, "--") {
			long, ok := shorts[name]
			if !ok {
				return nil, fmt.Errorf("unknown shorthand flag %q", arg)
			}
			name = long
		}
		s, known := specs[name]
		if !known {
			a.Forward = append(a.Forward, arg)
			continue
		}
		if s.value && !hasVal {
			if i+1 >= len(args) {
				return nil, fmt.Errorf("flag --%s needs a value", name)
			}
			i++
			val, hasVal = args[i], true
		}
		if !s.value {
			if !hasVal {
				val = "true"
			} else if _, err := strconv.ParseBool(val); err != nil && s.dest != forward {
				return nil, fmt.Errorf("flag --%s: invalid boolean %q", name, val)
			}
		}
		if s.dest != forward {
			a.flags[name] = append(a.flags[name], val)
		}
		if (s.dest == read || s.dest == forward) && name != "namespace" && name != "install" {
			tok := "--" + name
			if s.value || hasVal && val != "true" {
				tok += "=" + val
			}
			a.Forward = append(a.Forward, tok)
			if s.deps {
				a.ForwardDeps = append(a.ForwardDeps, tok)
			}
			if conn[name] {
				a.Conn = append(a.Conn, tok)
			}
		}
	}
	return a, nil
}

// String returns the last value of a flag ("" if unset).
func (a *Args) String(name string) string {
	v := a.flags[name]
	if len(v) == 0 {
		return ""
	}
	return v[len(v)-1]
}

// Strings returns every value of a repeatable flag.
func (a *Args) Strings(name string) []string { return a.flags[name] }

// Bool reports whether a boolean flag is set to true.
func (a *Args) Bool(name string) bool {
	b, _ := strconv.ParseBool(a.String(name))
	return b
}

// Has reports whether the flag was given at all.
func (a *Args) Has(name string) bool { return len(a.flags[name]) > 0 }
