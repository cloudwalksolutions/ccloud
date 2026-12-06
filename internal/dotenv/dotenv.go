package dotenv

import (
	"strconv"
	"strings"
)

type Var struct {
	Name, Value string
}

type Changes struct {
	Added, Changed []string
	Unchanged      int
	Differ         []Difference
}

type Difference struct {
	Name, Was, Is string
}

func Values(contents string) map[string]string {
	lines, defined := parse(contents)
	values := map[string]string{}
	for name, at := range defined {
		values[name] = valueOf(lines[at])
	}
	return values
}

func parse(contents string) ([]string, map[string]int) {
	if contents != "" && !strings.HasSuffix(contents, "\n") {
		contents += "\n"
	}
	lines := strings.SplitAfter(contents, "\n")
	defined := map[string]int{}
	for i, line := range lines {
		name, _, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && !strings.HasPrefix(name, "#") {
			defined[strings.TrimSpace(name)] = i
		}
	}
	return lines, defined
}

func valueOf(line string) string {
	_, value, _ := strings.Cut(line, "=")
	return unquote(strings.TrimSpace(value))
}

func Merge(existing string, vars []Var, force bool) (string, Changes) {
	var changes Changes
	lines, defined := parse(existing)
	for _, v := range vars {
		line := v.Name + "=" + quote(v.Value) + "\n"
		at, ok := defined[v.Name]
		if !ok {
			lines = append(lines, line)
			changes.Added = append(changes.Added, v.Name)
			continue
		}
		was := valueOf(lines[at])
		switch {
		case was == v.Value:
			changes.Unchanged++
		case force:
			lines[at] = line
			changes.Changed = append(changes.Changed, v.Name)
		default:
			changes.Differ = append(changes.Differ, Difference{Name: v.Name, Was: was, Is: v.Value})
		}
	}
	return strings.Join(lines, ""), changes
}

func quote(value string) string {
	if strings.ContainsAny(value, " #\"'\\\n\t$") {
		return strconv.Quote(value)
	}
	return value
}

func unquote(value string) string {
	if unquoted, err := strconv.Unquote(value); err == nil {
		return unquoted
	}
	return value
}
