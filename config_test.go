package main

import (
	"encoding/json"
	"os"
	"regexp"
	"testing"
)

// 更新清单的发布说明取自 CHANGELOG.md 中与版本同名的章节，构建在文件
// 存在时要求该章节；这里提前一步守住，免得直到打 tag 才发现。
func TestChangelogHasTheAppVersion(t *testing.T) {
	data, err := os.ReadFile("mygo.json")
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Version string         `json:"version"`
		Updates map[string]any `json:"updates"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Version == "" {
		t.Fatal("mygo.json: version 为空，已安装的应用无法比较版本")
	}
	if cfg.Updates["publicKey"] == "" || cfg.Updates["github"] == "" {
		t.Fatalf("mygo.json: 在线更新需要 updates.publicKey 与 updates.github，实际为 %v", cfg.Updates)
	}

	notes, err := os.ReadFile("CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	heading := regexp.MustCompile(`(?m)^## \[?` + regexp.QuoteMeta(cfg.Version) + `\]?( |$)`)
	if !heading.Match(notes) {
		t.Errorf("CHANGELOG.md 缺少 %q 的章节（## %s），该版本将没有 Release Notes", cfg.Version, cfg.Version)
	}
}
