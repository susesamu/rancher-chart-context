// Package helmexec runs the user's helm binary.
package helmexec

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
)

// Helm runs a helm binary. Bin defaults to "helm" on PATH.
type Helm struct {
	Bin string
}

func (h Helm) bin() string {
	if h.Bin == "" {
		return "helm"
	}
	return h.Bin
}

// Run returns helm's stdout. On failure the error includes helm's stderr.
func (h Helm) Run(ctx context.Context, args ...string) ([]byte, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, h.bin(), args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("helm %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

// Env returns `helm env` as a map (e.g. HELM_REPOSITORY_CONFIG).
func (h Helm) Env(ctx context.Context) (map[string]string, error) {
	out, err := h.Run(ctx, "env")
	if err != nil {
		return nil, err
	}
	env := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), "=")
		if !ok {
			continue
		}
		if uq, err := strconv.Unquote(v); err == nil {
			v = uq
		}
		env[k] = v
	}
	return env, sc.Err()
}

// Stream runs helm with its output going to stdout and stderr.
func (h Helm) Stream(ctx context.Context, stdout, stderr io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, h.bin(), args...)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("helm %s: %w", args[0], err)
	}
	return nil
}

// JSON runs helm and decodes its stdout into out.
func (h Helm) JSON(ctx context.Context, out any, args ...string) error {
	b, err := h.Run(ctx, args...)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("helm %s: decode output: %w", args[0], err)
	}
	return nil
}
