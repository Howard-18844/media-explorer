package power

import (
	"bufio"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/davidho/media-explorer/internal/config"
)

// A media root may hold several drives, each mounted on a folder inside it.

// mountsUnder lists the mount points below dir, as slash paths relative to it.
func (m *Monitor) mountsUnder(dir string) []string {
	f, err := os.Open(m.mounts)
	if err != nil {
		return nil
	}
	defer f.Close()
	// mountinfo writes a space, a tab, a newline and a backslash in octal.
	plain := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	prefix := strings.TrimSuffix(filepath.ToSlash(filepath.Clean(dir)), "/") + "/"
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		p := strings.Fields(sc.Text())
		if len(p) < 5 {
			continue
		}
		if rel, ok := strings.CutPrefix(plain.Replace(p[4]), prefix); ok && rel != "" {
			out = append(out, path.Clean(rel))
		}
	}
	return out
}

func within(rel, area string) bool {
	return area == "" || rel == area || strings.HasPrefix(rel, area+"/")
}

// DiskOf is the disk holding rel of root. Only the mount point is asked, so
// the drive is not woken to find out.
func (m *Monitor) DiskOf(root config.Root, rel string) string {
	if m == nil {
		return ""
	}
	at := ""
	for _, mount := range m.mountsUnder(root.Path) {
		if within(rel, mount) && len(mount) > len(at) {
			at = mount
		}
	}
	return m.Disk(filepath.Join(root.Path, filepath.FromSlash(at)))
}

// Filter is an SQL condition on files that holds for what lies on a resting
// drive, or "" when every drive is awake.
func (m *Monitor) Filter(roots []config.Root) (cond string, args []any) {
	if m == nil {
		return "", nil
	}
	var parts []string
	for _, r := range roots {
		areas := append([]string{""}, m.mountsUnder(r.Path)...)
		for _, a := range areas {
			if !m.Asleep(m.Disk(filepath.Join(r.Path, filepath.FromSlash(a)))) {
				continue
			}
			c := "root=?"
			args = append(args, r.Name)
			under := func(rel string) string {
				args = append(args, rel, rel+"/", rel+"0")
				return "(rel=? OR (rel>=? AND rel<?))"
			}
			if a != "" {
				c += " AND " + under(a)
			}
			// What is mounted further down is another area, with its own say.
			for _, b := range areas {
				if b != a && within(b, a) {
					c += " AND NOT " + under(b)
				}
			}
			parts = append(parts, "("+c+")")
		}
	}
	if len(parts) == 0 {
		return "", nil
	}
	return "(" + strings.Join(parts, " OR ") + ")", args
}
