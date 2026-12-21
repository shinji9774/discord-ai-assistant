package main

import (
	"reflect"
	"runtime/debug"
	"testing"
)

// 条件: 確かめる対象の 4 つの依存と、対象外の依存が載ったビルド情報
// 内容: 対象の 4 つだけを、モジュールパスから版への対応で返す
func TestDependencyVersions_ProbedAndOtherModules_ReturnsProbedModulesOnly(t *testing.T) {
	info := &debug.BuildInfo{Deps: []*debug.Module{
		{Path: "github.com/thomas-vilte/dave-go", Version: "v0.6.0"},
		{Path: "github.com/thomas-vilte/mls-go", Version: "v1.8.0"},
		{Path: "github.com/disgoorg/godave", Version: "v0.3.0"},
		{Path: "github.com/disgoorg/disgo", Version: "v0.20.0"},
		{Path: "github.com/tphakala/go-opus", Version: "v1.0.0"},
	}}

	got := dependencyVersions(info)

	want := map[string]string{
		"github.com/thomas-vilte/dave-go": "v0.6.0",
		"github.com/thomas-vilte/mls-go":  "v1.8.0",
		"github.com/disgoorg/godave":      "v0.3.0",
		"github.com/disgoorg/disgo":       "v0.20.0",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("dependencyVersions = %+v, want %+v", got, want)
	}
}

// 条件: ビルド情報はあるが、確かめる対象の依存が 1 つも載っていない
// 内容: 空の対応を返す
func TestDependencyVersions_NoProbedModules_ReturnsEmpty(t *testing.T) {
	info := &debug.BuildInfo{Deps: []*debug.Module{{Path: "github.com/tphakala/go-opus", Version: "v1.0.0"}}}

	got := dependencyVersions(info)

	if !reflect.DeepEqual(got, map[string]string{}) {
		t.Errorf("dependencyVersions = %+v, want empty", got)
	}
}

// 条件: ビルド情報が取れなかった（nil）
// 内容: 空の対応を返す
func TestDependencyVersions_NoBuildInfo_ReturnsEmpty(t *testing.T) {
	got := dependencyVersions(nil)

	if !reflect.DeepEqual(got, map[string]string{}) {
		t.Errorf("dependencyVersions(nil) = %+v, want empty", got)
	}
}
