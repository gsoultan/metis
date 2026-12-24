// Package personfields holds the rules for the facts a project keeps about
// its people: what a field may be, and what value a person may have for it.
//
// The one place they live, so the Fields page, a person's edit, an import and
// a sync cannot disagree about what a department or a grade may be.
package personfields

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/gsoultan/metis/server/domains/entities"
)

// Bounds on what a project may define.
const (
	// MaxFields is how many fields one project may keep. Each is a column on
	// the People page and a choice in every rule's field picker.
	MaxFields = 30
	// MaxOptions is how many values one choice field may offer.
	MaxOptions = 200
	// MaxLabelLength bounds a field's label and each of its options.
	MaxLabelLength = 100
	// MaxValueLength bounds a person's value for a text or person field.
	MaxValueLength = 255
)

// keyPattern is what a key may be: a name a decision table and a rule can
// write as starter.<key> without quoting.
var keyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

// reservedKeys are the names the starter variable already uses beside the
// fields. A field under one of them would be hidden by it, or hide it.
var reservedKeys = []string{"username", "display_name", "teams"}

var kinds = []string{entities.PersonFieldText, entities.PersonFieldChoice, entities.PersonFieldYesNo, entities.PersonFieldPerson, entities.PersonFieldNumber}

// Normalize trims a field's label and options and checks it is one a project
// may define. It says what is wrong in words a person can act on.
func Normalize(field entities.PersonField) (entities.PersonField, error) {
	field.Key = strings.TrimSpace(field.Key)
	field.Label = strings.TrimSpace(field.Label)
	field.Kind = strings.TrimSpace(field.Kind)
	if !keyPattern.MatchString(field.Key) {
		return field, fmt.Errorf("the key %q is not usable: use 1 to 40 lower-case letters, digits or _, starting with a letter, such as department", field.Key)
	}
	if field.Position < 0 {
		return field, fmt.Errorf("a field's position is 0 or more")
	}
	if slices.Contains(reservedKeys, field.Key) {
		return field, fmt.Errorf("%q is kept for who started a run; choose another key", field.Key)
	}
	if err := checkText("the label", field.Label); err != nil {
		return field, err
	}
	if !slices.Contains(kinds, field.Kind) {
		return field, fmt.Errorf("%q is not a kind of field; use %s", field.Kind, strings.Join(kinds, ", "))
	}
	options, err := normalizeOptions(field)
	if err != nil {
		return field, err
	}
	field.Options = options
	visibility, err := normalizeVisibility(field.Visibility)
	if err != nil {
		return field, err
	}
	field.Visibility = visibility
	return field, nil
}

// maxVisibilityRoles bounds the roles one field names.
const maxVisibilityRoles = 20

var visibilities = []string{entities.VisibleToEveryone, entities.VisibleToDesigners, entities.VisibleToAdmins, entities.VisibleToRoles}

// normalizeVisibility checks who may read a field's values, and keeps roles
// in the upper case roles are held in.
func normalizeVisibility(v entities.FieldVisibility) (entities.FieldVisibility, error) {
	v.Who = strings.TrimSpace(v.Who)
	if v.Who == "" {
		v.Who = entities.VisibleToEveryone
	}
	if !slices.Contains(visibilities, v.Who) {
		return v, fmt.Errorf("%q is not who may read a field; use %s", v.Who, strings.Join(visibilities, ", "))
	}
	if v.Who != entities.VisibleToRoles {
		if len(v.Roles) > 0 {
			return v, fmt.Errorf("roles are named only when the field is read by chosen roles")
		}
		if v.Who == entities.VisibleToEveryone {
			v.ShowInMatches = false
			return entities.FieldVisibility{}, nil
		}
		return v, nil
	}
	if len(v.Roles) == 0 || len(v.Roles) > maxVisibilityRoles {
		return v, fmt.Errorf("name 1 to %d roles that may read the field", maxVisibilityRoles)
	}
	roles := make([]string, 0, len(v.Roles))
	for _, role := range v.Roles {
		role = strings.ToUpper(strings.TrimSpace(role))
		if err := checkText("a role", role); err != nil {
			return v, err
		}
		if !slices.Contains(roles, role) {
			roles = append(roles, role)
		}
	}
	v.Roles = roles
	return v, nil
}

func normalizeOptions(field entities.PersonField) ([]string, error) {
	if field.Kind != entities.PersonFieldChoice {
		if len(field.Options) > 0 {
			return nil, fmt.Errorf("only a choice field has options; %q is %s", field.Label, field.Kind)
		}
		return nil, nil
	}
	if len(field.Options) == 0 {
		return nil, fmt.Errorf("a choice field needs at least one option to choose from")
	}
	if len(field.Options) > MaxOptions {
		return nil, fmt.Errorf("a choice field has at most %d options", MaxOptions)
	}
	out := make([]string, 0, len(field.Options))
	seen := map[string]bool{}
	for _, option := range field.Options {
		option = strings.TrimSpace(option)
		if err := checkText("an option", option); err != nil {
			return nil, err
		}
		folded := strings.ToLower(option)
		if seen[folded] {
			return nil, fmt.Errorf("the option %q is listed twice", option)
		}
		seen[folded] = true
		out = append(out, option)
	}
	return out, nil
}

// checkText refuses an empty, overlong or control-character-bearing label.
func checkText(what, text string) error {
	if text == "" {
		return fmt.Errorf("%s is empty", what)
	}
	if utf8.RuneCountInString(text) > MaxLabelLength {
		return fmt.Errorf("%s is longer than %d characters", what, MaxLabelLength)
	}
	if hasControl(text) {
		return fmt.Errorf("%s holds a control character", what)
	}
	return nil
}

func hasControl(text string) bool {
	return strings.ContainsFunc(text, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

// VisibilityChanged reports whether saving asked changes who may read a
// field that is now readable as current says, read as a save would store
// both.
func VisibilityChanged(current, asked entities.FieldVisibility) (bool, error) {
	before, err := normalizeVisibility(current)
	if err != nil {
		before = current
	}
	after, err := normalizeVisibility(asked)
	if err != nil {
		return false, err
	}
	return !reflect.DeepEqual(before, after), nil
}
