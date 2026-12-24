package logs

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/bjhara/sandbox-studio/internal/run"
)

type stub struct{ res run.Result }

func (s stub) Run(context.Context, run.Cmd) (run.Result, error) { return s.res, nil }

func TestOutputFromSandboxesAndInputStayOutOfTheLog(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	secret := run.Result{Code: 1, Stdout: "s3cret", Stderr: "s3cret"}
	_, _ = Runner{stub{secret}, log}.Run(t.Context(), run.Cmd{Name: "sbx", Args: []string{"--cloud", "exec", "-i", "sbx_1", "bash", "-s"}, Stdin: "s3cret"})
	_, _ = Runner{stub{run.Result{Stdout: "s3cret"}}, log}.Run(t.Context(), run.Cmd{Name: "gh", Args: []string{"auth", "token"}})
	_, _ = Runner{stub{run.Result{Code: 1, Stderr: "no such port"}}, log}.Run(t.Context(), run.Cmd{Name: "sbx", Args: []string{"--cloud", "port", "publish"}})
	got := buf.String()
	if strings.Contains(got, "s3cret") {
		t.Errorf("a secret was logged:\n%s", got)
	}
	for _, want := range []string{"sbx exec -i sbx_1", "gh auth token", "no such port"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing in:\n%s", want, got)
		}
	}
}

func TestTheFileIsMovedAsideWhenItIsLarge(t *testing.T) {
	path := Path(t.TempDir())
	f := &file{path: path, limit: 100}
	if err := f.open(); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		if _, err := f.Write([]byte(strings.Repeat("x", 39) + "\n")); err != nil {
			t.Fatal(err)
		}
	}
	_ = f.Close()
	for _, p := range []string{path, path + ".old"} {
		if info, err := os.Stat(p); err != nil || info.Size() != 80 {
			t.Errorf("%s: %v %v", p, info, err)
		}
	}
	if _, err := f.Write([]byte("x")); err == nil {
		t.Error("writing after Close must fail")
	}
}
