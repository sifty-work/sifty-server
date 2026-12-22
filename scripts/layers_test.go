package scripts

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runLayers(t *testing.T, fixture string) (string, error) {
	t.Helper()
	root := filepath.Join("testdata", fixture)
	out, err := exec.Command("bash", "layers.sh", root, filepath.Join(root, "layers.txt")).CombinedOutput()
	return string(out), err
}

func TestLayersRefusesTableOfAnotherOwner(t *testing.T) {
	t.Run("a package outside the owner that names the table is refused, naming package, table and rule", func(t *testing.T) {
		out, err := runLayers(t, "tables_foreign_reader")
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			t.Fatalf("layers.sh must exit with status 1, got %v\n%s", err, out)
		}
		for _, want := range []string{"internal/reader", "note", "A-TABLES"} {
			if !strings.Contains(out, want) {
				t.Errorf("output must name %q:\n%s", want, out)
			}
		}
	})
	t.Run("the owner's own access passes", func(t *testing.T) {
		out, err := runLayers(t, "tables_owner_only")
		if err != nil {
			t.Fatalf("layers.sh must pass: %v\n%s", err, out)
		}
	})
}
