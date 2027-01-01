package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadsItsNameFromTheNamespace(t *testing.T) {
	file := filepath.Join(t.TempDir(), "namespace")
	os.WriteFile(file, []byte("top-secret-prod\n"), 0o600)
	none := func(string) string { return "" }

	c := load(none, file)
	if c.ResourceName() != "top-secret-prod" || c.Service != "top-secret" || c.Environment != "prod" || c.BucketPrefix() != "linkly-top-secret-prod-" || !c.UseAWS {
		t.Errorf("got %+v", c)
	}
	if c := load(none, file+"missing"); c.UseAWS || c.Environment != "local" {
		t.Errorf("outside a cluster: got %+v", c)
	}
}
