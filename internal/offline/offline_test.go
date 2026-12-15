// Package offline holds a guard test for the project's core promise: the
// executable contains no network code at all.
package offline

import (
	"os/exec"
	"strings"
	"testing"
)

// forbidden reports import paths that would bring networking into the binary.
func forbidden(pkg string) bool {
	switch {
	case pkg == "net", strings.HasPrefix(pkg, "net/"),
		strings.HasPrefix(pkg, "crypto/tls"),
		strings.Contains(pkg, "golang.org/x/net"),
		strings.Contains(pkg, "golang.org/x/sys"), // pulls in "net" on Windows
		pkg == "plugin":
		return true
	}
	return false
}

func TestExecutableLinksNoNetworkPackages(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "autocorrector-es/cmd/autocorrector")
	cmd.Env = append(cmd.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	for pkg := range strings.FieldsSeq(string(out)) {
		if forbidden(pkg) {
			t.Errorf("the executable depends on %q: networking must never be linked in", pkg)
		}
	}
}
