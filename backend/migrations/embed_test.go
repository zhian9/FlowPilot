package migrations

import "testing"

func TestEmbeddedMigrationsIncludeV2Tables(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"0006_node_approvals.up.sql", "0006_node_approvals.down.sql",
		"0007_run_checklist_items.up.sql", "0007_run_checklist_items.down.sql",
	} {
		data, err := FS.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if len(data) == 0 {
			t.Errorf("%s is empty", name)
		}
	}
}
