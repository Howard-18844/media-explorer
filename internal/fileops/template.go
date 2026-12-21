package fileops

import (
	"cmp"
	"database/sql"
	"errors"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/davidho/media-explorer/internal/volumes"
)

// Placeholders are what a name can be made of, in the order they are offered.
var Placeholders = []string{"rj", "title", "circle", "cv", "series", "author", "date", "year", "original title", "name", "first name"}

var placeRe = regexp.MustCompile(`\{([^{}]*)\}`)

// CheckTemplate says what is wrong with a template (nil: nothing).
func CheckTemplate(tmpl string) error {
	found := placeRe.FindAllStringSubmatch(tmpl, -1)
	for _, m := range found {
		if !slices.Contains(Placeholders, strings.ToLower(m[1])) {
			return Refusal("“{" + m[1] + "}” means nothing here. Pick from the list.")
		}
	}
	rest := placeRe.ReplaceAllString(tmpl, "")
	switch {
	case strings.ContainsAny(rest, "{}"):
		return Refusal("A bracket { or } is left open.")
	case len(found) == 0:
		return Refusal("Use at least one of the placeholders, or all of them would get the same name.")
	case strings.ContainsAny(rest, reservedChars):
		return Refusal(`A name can't contain any of \ / : * ? " < > |`)
	}
	return nil
}

// Preview is the name a template gives one folder or file.
type Preview struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Dir  bool   `json:"dir,omitempty"`
	// NewName is "" when none could be made.
	NewName string   `json:"newName,omitempty"`
	Missing []string `json:"missing,omitempty"` // placeholders nothing is known for
	Cut     bool     `json:"cut,omitempty"`     // the title was too long for a drive
	Error   string   `json:"error,omitempty"`   // why it can't have that name
}

// FromTemplate works out the names tmpl gives, without renaming anything.
func (s *Service) FromTemplate(paths []string, tmpl string) ([]Preview, error) {
	if err := CheckTemplate(tmpl); err != nil {
		return nil, err
	}
	out := []Preview{}
	at := map[string]int{} // folder and new name -> the first that gets it
	for _, p := range paths {
		pr := Preview{Path: p, Name: path.Base(p)}
		pl, err := s.find(p)
		if err == nil {
			pr.Name, pr.Dir = pl.row.Name, pl.row.IsDir
			err = s.fill(&pr, pl, tmpl)
		}
		if err != nil {
			pr.Error = Explain(err)
			out = append(out, pr)
			continue
		}
		key := client(pl.row.Root, pl.row.ParentRel) + "/" + lower(pr.NewName)
		if i, twice := at[key]; twice && pr.NewName != pr.Name {
			pr.Error = "“" + out[i].Name + "” gets the same name."
		} else if !twice {
			at[key] = len(out)
		}
		out = append(out, pr)
	}
	return out, nil
}

func (s *Service) fill(pr *Preview, p place, tmpl string) error {
	vals, known, err := s.fields(p)
	if err != nil {
		return err
	}
	stem, ext := splitName(p.row.Name, p.row.IsDir)
	vals["name"] = stem
	if vals["first name"] == "" {
		vals["first name"] = stem
	} else {
		vals["first name"], _ = splitName(vals["first name"], p.row.IsDir)
	}
	used := map[string]bool{}
	for _, m := range placeRe.FindAllStringSubmatch(tmpl, -1) {
		k := strings.ToLower(m[1])
		if vals[k] == "" && !used[k] {
			pr.Missing = append(pr.Missing, k)
		}
		used[k] = true
	}
	if !known && len(pr.Missing) > 0 {
		pr.Missing = nil
		return Refusal("Nothing is known about it yet. Use “Find details” first.")
	}
	build := func() string {
		return tidy(placeRe.ReplaceAllStringFunc(tmpl, func(m string) string { return vals[strings.ToLower(m[1:len(m)-1])] })) + ext
	}
	name := build()
	// Titles are long. The longest part gives way, so the code and the circle
	// stay; a little room is left for a number.
	const room = maxName - 12
	for range 4 {
		if nameLen(name) <= room {
			break
		}
		longest := ""
		for k := range used {
			if longest == "" || nameLen(vals[k]) > nameLen(vals[longest]) || (nameLen(vals[k]) == nameLen(vals[longest]) && k < longest) {
				longest = k
			}
		}
		vals[longest] = shorten(vals[longest], max(0, nameLen(vals[longest])-(nameLen(name)-room)))
		pr.Cut = true
		name = build()
	}
	if err := checkName(name, p.row.Name, p.row.IsDir); err != nil {
		return err
	}
	pr.NewName = name
	if name == p.row.Name {
		return nil
	}
	if volumes.InTrash(p.root, joinRel(p.row.ParentRel, name)) {
		return Refusal("“Delete” is where deleted files go. Pick another name.")
	}
	if !s.online(p.root, p.row.Rel) {
		return isOffline
	}
	dir, err := s.folder(p.root, p.row.ParentRel)
	if err != nil {
		return err
	}
	fi, err := os.Lstat(filepath.Join(dir, p.row.Name))
	if err != nil {
		return err
	}
	if ok, _, err := free(dir, name, fi); err != nil {
		return err
	} else if !ok {
		return errTaken
	}
	return nil
}

var (
	emptyPair = regexp.MustCompile(`\(\s*\)|\[\s*\]|【\s*】|（\s*）|「\s*」|『\s*』|［\s*］`)
	spaces    = regexp.MustCompile(`\s+`)
)

// tidy removes what a missing part leaves behind: empty brackets, doubled
// spaces, a dash with nothing beside it.
func tidy(s string) string {
	s = emptyPair.ReplaceAllString(s, " ")
	s = spaces.ReplaceAllString(s, " ")
	for strings.Contains(s, " - - ") {
		s = strings.ReplaceAll(s, " - - ", " - ")
	}
	s = strings.TrimSpace(s)
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(s+" ", "- "), " - "))
	return strings.TrimRight(strings.TrimSuffix(s, " -"), " .")
}

// fields are the known values for p; known says whether the work was
// recognised at all.
func (s *Service) fields(p place) (vals map[string]string, known bool, err error) {
	vals = map[string]string{}
	var first string
	err = s.DB.QueryRow(`SELECT name FROM first_names WHERE root=? AND rel=?`, p.row.Root, p.row.Rel).Scan(&first)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, false, err
	}
	vals["first name"] = first
	var code, title, zht, zhs, released string
	err = s.DB.QueryRow(`SELECT code, title, title_zht, title_zhs, released FROM works WHERE root=? AND rel=? AND state='ok'`,
		p.row.Root, p.row.Rel).Scan(&code, &title, &zht, &zhs, &released)
	if errors.Is(err, sql.ErrNoRows) {
		return vals, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	vals["rj"], vals["title"], vals["original title"] = clean(code), clean(cmp.Or(zht, zhs, title)), clean(title)
	if len(released) >= 10 {
		vals["date"] = released[:10]
	}
	if len(released) >= 4 {
		vals["year"] = released[:4]
	}
	rows, err := s.DB.Query(`SELECT kind, name FROM work_terms WHERE root=? AND rel=? AND kind IN ('maker','actor','series','author') ORDER BY pos`, p.row.Root, p.row.Rel)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	key := map[string]string{"maker": "circle", "actor": "cv", "series": "series", "author": "author"}
	for rows.Next() {
		var kind, name string
		if err := rows.Scan(&kind, &name); err != nil {
			return nil, false, err
		}
		k := key[kind]
		if vals[k] != "" {
			vals[k] += ", "
		}
		vals[k] += clean(name)
	}
	return vals, true, rows.Err()
}
