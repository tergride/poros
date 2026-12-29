package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestMobilePreviewContract(t *testing.T) {
	root := filepath.Join("..", "..", "src-tauri", "android")
	if _, err := os.Stat(root); os.IsNotExist(err) {
		t.Skip("the Android project is absent")
	}
	data, err := os.ReadFile(filepath.Join(root, "src", "androidTest", "assets", "mobile-previews.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases map[string]map[string]any
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	check := func(kind string, p *MobilePreview) {
		t.Helper()
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		var actual map[string]any
		if err := json.Unmarshal(raw, &actual); err != nil {
			t.Fatal(err)
		}
		// Compare the entire wire object, including unexpected fields.
		token, ok := actual["token"].(string)
		if !ok || token == "" {
			t.Fatal("missing confirmation token")
		}
		actual["token"] = cases[kind]["token"]
		if kind == "backup" {
			backup, _ := actual["backup"].(map[string]any)
			created, _ := backup["created"].(float64)
			if created <= 0 {
				t.Fatal("missing creation time")
			}
			backup["created"] = float64(0)
		}
		if !reflect.DeepEqual(actual, cases[kind]) {
			t.Fatalf("%s preview differs from mobile-previews.json", kind)
		}
	}
	open := func() *Engine {
		t.Helper()
		e, err := OpenMobile(Config{DataDir: tempDir(t)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { e.Close() })
		return e
	}
	source := open()
	preview, err := source.PreviewMobile(t.Context(), "text", vless("edge.example", "Москва"), "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	check("text", preview)
	if err := preview.Confirm(preview.Token, false); err != nil {
		t.Fatal(err)
	}
	file, err := source.CreateBackup(BackupParts{Parts: []string{BackupProfiles, BackupRouting}, Password: "sample"})
	if err != nil {
		t.Fatal(err)
	}
	restore, err := open().PreviewMobile(t.Context(), "backup", file.Text, "", "sample", "")
	if err != nil {
		t.Fatal(err)
	}
	check("backup", restore)
}
