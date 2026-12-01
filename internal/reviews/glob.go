package reviews

import (
	"errors"
	"path"
	"strings"
)

// doubleStar is the segment that stands for any number of whole segments.
const doubleStar = "**"

// matchGlob says the glob matches the path, one segment at a time, as
// path.Match matches one segment. ** stands for any number of whole
// segments, none included, so **/*.md matches README.md at the top too.
func matchGlob(glob, name string) bool {
	return matchSegments(strings.Split(glob, "/"), strings.Split(name, "/"))
}

func matchSegments(glob, name []string) bool {
	if len(glob) == 0 {
		return len(name) == 0
	}
	if glob[0] == doubleStar {
		for skip := 0; skip <= len(name); skip++ {
			if matchSegments(glob[1:], name[skip:]) {
				return true
			}
		}
		return false
	}
	if len(name) == 0 {
		return false
	}
	ok, err := path.Match(glob[0], name[0])
	return err == nil && ok && matchSegments(glob[1:], name[1:])
}

// checkGlob refuses a glob that no changed path could match as the person
// meant it: an empty one, an absolute one, one with a bad pattern, or one
// with an empty, . or .. segment. GitHub names a changed path from the
// repository root with none of those.
func checkGlob(glob string) error {
	body := strings.TrimPrefix(glob, "!")
	if body == "" || strings.HasPrefix(body, "/") {
		return errors.New("a glob is a path from the repository root, such as docs/adr/**")
	}
	for _, segment := range strings.Split(body, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return errors.New("a glob has no empty, . or .. segment")
		}
		if _, err := path.Match(segment, ""); err != nil {
			return err
		}
	}
	return nil
}
