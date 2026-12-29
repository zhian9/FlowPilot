package migrations

import "testing"

func TestEmbeddedMigrationsIncludeNodeApprovals(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"0006_node_approvals.up.sql", "0006_node_approvals.down.sql"} {
		data, err := FS.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if len(data) == 0 {
			t.Errorf("%s is empty", name)
		}
	}
}
