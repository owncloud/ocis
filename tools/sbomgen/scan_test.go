package main

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A replaced module keeps the identity from go.mod and its edges, and takes license and source from the
// replacement.
func TestReplacedGoModuleKeepsIdentityAndEdges(t *testing.T) {
	// setup: app -> orig@v1.0.0 (replaced by the local fork), orig -> dep@v1.0.0 (replaced by a local dir)
	dir := t.TempDir()
	write(t, filepath.Join(dir, "app/go.mod"), "module example.com/app\n\ngo 1.21\n\nrequire example.com/orig v1.0.0\n\n"+
		"replace example.com/orig => ../fork\n\nreplace example.com/dep => ../dep\n")
	write(t, filepath.Join(dir, "fork/go.mod"), "module example.com/fork\n\ngo 1.21\n\nrequire example.com/dep v1.0.0\n")
	write(t, filepath.Join(dir, "fork/LICENSE"), mitLicense)
	write(t, filepath.Join(dir, "dep/go.mod"), "module example.com/dep\n\ngo 1.21\n")

	// run
	s := newScanner("1.0.0", map[string]bool{})
	s.addGoModule(filepath.Join(dir, "app"))

	// check
	byName := map[string]string{}
	for _, p := range s.doc.Packages[1:] {
		byName[p.PackageName] = p.PackageExternalReferences[0].Locator
		if p.PackageName == "example.com/orig" && p.PackageComment == "" {
			t.Errorf("replaced module %s has no comment about the replacement", p.PackageName)
		}
	}
	if byName["example.com/orig"] != "pkg:golang/example.com/orig@v1.0.0" {
		t.Errorf("replaced module must keep its go.mod identity, got packages %v", byName)
	}
	if _, wrong := byName["example.com/fork"]; wrong {
		t.Errorf("the replacement path must not become a package: %v", byName)
	}
	orig := s.find(shortID("Package-go", "example.com/orig@v1.0.0"))
	dep := s.find(shortID("Package-go", "example.com/dep@v1.0.0"))
	if orig == nil || dep == nil {
		t.Fatalf("missing packages: %v", byName)
	}
	if !s.edges[string(s.root)+">"+string(orig.PackageSPDXIdentifier)] {
		t.Error("missing edge root -> orig")
	}
	if !s.edges[string(orig.PackageSPDXIdentifier)+">"+string(dep.PackageSPDXIdentifier)] {
		t.Error("missing edge orig -> dep: edges of a replaced module were dropped")
	}
	if orig.PackageLicenseDeclared != "MIT" {
		t.Errorf("license must come from the replacement, got %q", orig.PackageLicenseDeclared)
	}
}

func TestLicenseFromFiles(t *testing.T) {
	cases := []struct {
		name string
		ids  map[string]bool
		want string
	}{
		{"none", map[string]bool{}, noAssertion},
		{"one", map[string]bool{"MIT": true}, "MIT"},
		{"dual licensed is not AND", map[string]bool{"MIT": true, "Apache-2.0": true}, noAssertion},
	}
	for _, c := range cases {
		if got := licenseFromFiles(c.ids); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

const mitLicense = `MIT License

Copyright (c) 2020 Someone

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
`
