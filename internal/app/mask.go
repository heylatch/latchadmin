package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
)

// Secrets in a server's JSON files are shown masked: tokenMask stands in for every text or number whose key, or the key
// of anything around it, looks like a secret's (IsSecretKey). Saving the mask keeps the stored value.
const tokenMask = "********"

// decodeJSON reads one JSON value. Numbers stay as they are written: a long id must not come back rounded.
func decodeJSON(raw []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("there is more after the end of the JSON")
	}
	return nil
}

func isSecretValue(v any) bool {
	switch x := v.(type) {
	case string:
		return x != ""
	case json.Number:
		return x != "0"
	}
	return false
}

// masked is a copy of v with its secrets masked. inside: v belongs to a key that looks like a secret's.
func masked(v any, inside bool) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = masked(e, inside || IsSecretKey(k))
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = masked(e, inside)
		}
		return out
	}
	if inside && isSecretValue(v) {
		return tokenMask
	}
	return v
}

// secretTexts lists the texts of v that masked hides.
func secretTexts(v any, inside bool) []string {
	var out []string
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			out = append(out, secretTexts(e, inside || IsSecretKey(k))...)
		}
	case []any:
		for _, e := range x {
			out = append(out, secretTexts(e, inside)...)
		}
	case string:
		if inside && x != "" {
			out = append(out, x)
		}
	}
	return out
}

func hasMask(v any, inside bool) bool { return slices.Contains(secretTexts(v, inside), tokenMask) }

// unmasked is v with every mask replaced by the value old has in that place. A mask without one is an error: guessing
// could save the wrong secret, and leaving it out would lose one.
func unmasked(v, old any, inside bool, path string) (any, error) {
	if !hasMask(v, inside) {
		return v, nil
	}
	again := fmt.Errorf("%s: enter the value again. %s keeps a stored value, and there is none for this place", path, tokenMask)
	switch x := v.(type) {
	case string:
		if !isSecretValue(old) {
			return nil, again
		}
		return old, nil
	case map[string]any:
		o, _ := old.(map[string]any)
		out := make(map[string]any, len(x))
		for k, e := range x {
			p := k
			if path != "" {
				p = path + "." + k
			}
			var err error
			if out[k], err = unmasked(e, o[k], inside || IsSecretKey(k), p); err != nil {
				return nil, err
			}
		}
		return out, nil
	case []any:
		o, _ := old.([]any)
		out := slices.Clone(x)
		from := matchItems(x, o, inside)
		for i, e := range x {
			if !hasMask(e, inside) {
				continue
			}
			if from[i] < 0 {
				return nil, again
			}
			var err error
			if out[i], err = unmasked(e, o[from[i]], inside, fmt.Sprintf("%s[%d]", path, i+1)); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	return v, nil
}

// matchItems finds the stored item behind each item of a list that may have been reordered, shortened or edited, or
// -1 when that isn't certain: an item that looks the same first, then the one in the same place of a list that is as
// long as before.
func matchItems(items, old []any, inside bool) []int {
	same := len(items) == len(old)
	looks := make([]any, len(old))
	for j, o := range old {
		looks[j] = masked(o, inside)
	}
	from, taken := make([]int, len(items)), make([]bool, len(old))
	for i, e := range items {
		from[i] = -1
		if same && reflect.DeepEqual(looks[i], e) {
			from[i], taken[i] = i, true
		}
	}
	for i, e := range items {
		if from[i] >= 0 {
			continue
		}
		at, sure := -1, true
		for j := range old {
			if !reflect.DeepEqual(looks[j], e) {
				continue
			}
			if at < 0 {
				at = j
			} else if !reflect.DeepEqual(old[at], old[j]) {
				sure = false // two that look alike hold different secrets
			}
		}
		if at >= 0 && sure {
			from[i], taken[at] = at, true
		}
	}
	for i := range items {
		if same && from[i] < 0 && !taken[i] {
			from[i] = i
		}
	}
	return from
}
