package pkguse

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

var counts sync.Map

func Record(registry, name string) {
	v, _ := counts.LoadOrStore(registry+":"+name, new(int64))
	atomic.AddInt64(v.(*int64), 1)
}

func Dump() {
	out := os.Stdout
	if d := os.Getenv("REVA_PKG_USE_DIR"); d != "" {
		if fh, err := os.Create(filepath.Join(d, fmt.Sprintf("pkg_use.%d.%d.txt", os.Getpid(), time.Now().UnixNano()))); err == nil {
			defer fh.Close()
			out = fh
		}
	}
	var lines []string
	counts.Range(func(k, v any) bool {
		lines = append(lines, fmt.Sprintf("REVA_PKG_USE %s %d", k.(string), atomic.LoadInt64(v.(*int64))))
		return true
	})
	sort.Strings(lines)
	for _, l := range lines {
		fmt.Fprintln(out, l)
	}
}
