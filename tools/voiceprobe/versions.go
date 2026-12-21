package main

import "runtime/debug"

// probedModules は、実機確認の結果に版を添える依存のモジュールパス。
var probedModules = []string{
	"github.com/thomas-vilte/dave-go",
	"github.com/thomas-vilte/mls-go",
	"github.com/disgoorg/godave",
	"github.com/disgoorg/disgo",
}

// dependencyVersions は、ビルド情報から probedModules の版を、モジュールパスから版への対応で返す。
func dependencyVersions(info *debug.BuildInfo) map[string]string {
	versions := map[string]string{}
	if info == nil {
		return versions
	}
	for _, dep := range info.Deps {
		for _, path := range probedModules {
			if dep.Path == path {
				versions[path] = dep.Version
			}
		}
	}
	return versions
}
