// @author Seok Kyun. Choi.
// @since 2026-10-23
package cli

import (
	"strings"
	"testing"
)

func TestCleanYesRequiresOnly(t *testing.T) {
	cmd := NewRootCmd()
	cmd.SetArgs([]string{"clean", "--yes"})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "--only") {
		t.Errorf("err = %v, want an error mentioning --only", err)
	}
}

func TestCleanYesRejectsPreviewFlags(t *testing.T) {
	for _, args := range [][]string{
		{"clean", "--yes", "--only", "trash", "--dry-run"},
		{"clean", "--yes", "--only", "trash", "--format", "json"},
	} {
		cmd := NewRootCmd()
		cmd.SetArgs(args)
		err := cmd.Execute()
		if err == nil || !strings.Contains(err.Error(), "--yes") {
			t.Errorf("%v: err = %v, want --yes to be rejected with preview flags", args, err)
		}
	}
}

func TestRefuseRoot(t *testing.T) {
	if refuseRoot(0) == nil {
		t.Error("euid 0 must be refused")
	}
	if refuseRoot(501) != nil {
		t.Error("normal user must be allowed")
	}
}
