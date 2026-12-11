package entities

// StarterVariable is the variable a run keeps who started it in, as they were
// when it started: {"username", "display_name", "teams", and each person field
// by its key}. Metis writes it; a start, a task completion or any other caller
// that sends it is refused, because a process routes work by it.
const StarterVariable = "starter"

// Starter is who started a run, as the People directory had them when it
// started. Fields are the person's person-field values by key.
type Starter struct {
	Username    string
	DisplayName string
	Teams       []string
	Fields      map[string]string
}

// Variable is the starter as the run's starter variable holds it. Fields sit
// beside username and display_name, so a decision table reads
// starter.department; a field whose key is one of those three is refused when
// it is defined, so neither can hide the other.
func (s Starter) Variable() map[string]any {
	out := make(map[string]any, len(s.Fields)+3)
	for key, value := range s.Fields {
		out[key] = value
	}
	out["username"] = s.Username
	out["display_name"] = s.DisplayName
	teams := make([]any, len(s.Teams))
	for i, team := range s.Teams {
		teams[i] = team
	}
	out["teams"] = teams
	return out
}
