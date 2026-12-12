package personfields

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gsoultan/metis/server/domains/entities"
)

// Clean checks a person's values against the project's fields and returns
// them as stored: a choice in its option's spelling, a yes/no as yes or no.
//
// An empty value is kept as empty, which the caller reads as "clear it". A key
// the project has no field for is refused rather than dropped: a value that
// silently disappears is a person who silently stops matching a rule.
func Clean(fields []entities.PersonField, values map[string]string) (map[string]string, error) {
	byKey := make(map[string]entities.PersonField, len(fields))
	for _, field := range fields {
		byKey[field.Key] = field
	}
	out := make(map[string]string, len(values))
	for key, value := range values {
		field, known := byKey[key]
		if !known {
			return nil, fmt.Errorf("this project has no person field %q", key)
		}
		cleaned, err := cleanValue(field, strings.TrimSpace(value))
		if err != nil {
			return nil, err
		}
		out[key] = cleaned
	}
	return out, nil
}

func cleanValue(field entities.PersonField, value string) (string, error) {
	if value == "" {
		return "", nil
	}
	switch field.Kind {
	case entities.PersonFieldChoice:
		return choiceValue(field, value)
	case entities.PersonFieldYesNo:
		return yesNoValue(field, value)
	case entities.PersonFieldNumber:
		return numberValue(field, value)
	default:
		return textValue(field, value)
	}
}

func choiceValue(field entities.PersonField, value string) (string, error) {
	for _, option := range field.Options {
		if strings.EqualFold(option, value) {
			return option, nil
		}
	}
	return "", fmt.Errorf("%q is not one of the choices for %s: %s", value, field.Label, strings.Join(field.Options, ", "))
}

func yesNoValue(field entities.PersonField, value string) (string, error) {
	switch strings.ToLower(value) {
	case "yes", "y", "true", "1":
		return entities.PersonFieldYes, nil
	case "no", "n", "false", "0":
		return entities.PersonFieldNo, nil
	}
	return "", fmt.Errorf("%s is yes or no, not %q", field.Label, value)
}

// numberValue keeps a number in one spelling, so 1,000 typed in a sheet and
// 1000 typed on a page are the same value: digits, an optional minus and an
// optional point, with thousands separators dropped.
func numberValue(field entities.PersonField, value string) (string, error) {
	number, ok := ParseNumber(value)
	if !ok {
		return "", fmt.Errorf("%s is a number, not %q", field.Label, value)
	}
	return FormatNumber(number), nil
}

// ParseNumber reads a number as a person types one, allowing thousands
// separators written as commas or underscores.
func ParseNumber(value string) (float64, bool) {
	cleaned := strings.NewReplacer(",", "", "_", "", " ", "").Replace(strings.TrimSpace(value))
	if cleaned == "" {
		return 0, false
	}
	number, err := strconv.ParseFloat(cleaned, 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, false
	}
	return number, true
}

// FormatNumber is the one spelling a number is kept in.
func FormatNumber(number float64) string { return strconv.FormatFloat(number, 'f', -1, 64) }

func textValue(field entities.PersonField, value string) (string, error) {
	if utf8.RuneCountInString(value) > MaxValueLength {
		return "", fmt.Errorf("%s is at most %d characters", field.Label, MaxValueLength)
	}
	if hasControl(value) {
		return "", fmt.Errorf("%s holds a control character", field.Label)
	}
	return value, nil
}

// Merge applies cleaned changes to what a person had: a value sets it, an
// empty one clears it. The result holds no empty values.
func Merge(current, changes map[string]string) map[string]string {
	out := make(map[string]string, len(current)+len(changes))
	for key, value := range current {
		out[key] = value
	}
	for key, value := range changes {
		if value == "" {
			delete(out, key)
			continue
		}
		out[key] = value
	}
	return out
}
