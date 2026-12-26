package localapi

import (
	_ "embed"
	"strings"
)

//go:embed skill.md
var skill string

func Skill(address string) string {
	return strings.ReplaceAll(skill, "{{address}}", address)
}
