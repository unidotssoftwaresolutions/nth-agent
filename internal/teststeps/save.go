package teststeps

// Save is a test as NthCase is sent it: these fields and no others. There is none for a picture, a phone, or a web address, and what an AI
// tool gives (a name, checks, the names of saved logins, an app) has a place of its own beside the steps, never in one.
type Save struct {
	PackageID    string  `json:"packageId,omitempty"`
	AppID        string  `json:"appId,omitempty"` // in place of PackageID, once the person has said which of several apps it is
	Platform     string  `json:"platform,omitempty"`
	Name         string  `json:"name"`
	AgentVersion string  `json:"agentVersion,omitempty"`
	Steps        []Saved `json:"steps"`
	Checks       []Check `json:"checks,omitempty"`
}

// Saved is one step of it.
type Saved struct {
	Order           int    `json:"order"`
	Number          int    `json:"number"` // the action's number, as the person sees it; sentences about the step use it
	Kind            string `json:"kind"`
	Instruction     string `json:"instruction"`
	Selector        string `json:"selector,omitempty"`
	Value           string `json:"value,omitempty"`
	Secret          bool   `json:"secret,omitempty"` // it typed a secret, and nobody has said which saved login that is
	Direction       string `json:"direction,omitempty"`
	ScrollContainer string `json:"scrollContainer,omitempty"`
}

// Check is what to check after a step: a text the screen shows, and the address of the element that shows it if the agent found one, or words.
type Check struct {
	After    int    `json:"after"` // the step's order
	Shows    string `json:"shows,omitempty"`
	Check    string `json:"check,omitempty"`
	Selector string `json:"selector,omitempty"`
}

// Saved is the steps as they are sent. logins is the saved login of a step that typed one, by its place in t.Steps: such as Login.password. A
// STEP THAT TYPED A SECRET HOLDS A LOGIN'S NAME OR THE WORD THAT IT WAS ONE, never what was typed.
func (t Test) Saved(logins map[int]string) []Saved {
	steps := make([]Saved, len(t.Steps))
	for i, s := range t.Steps {
		steps[i] = Saved{Order: i + 1, Number: s.Actions[0], Kind: s.Kind, Instruction: s.Instruction, Selector: s.Selector, Value: s.Value,
			Direction: s.Direction, ScrollContainer: s.ScrollContainer}
		switch login := logins[i]; {
		case login != "":
			steps[i].Value, steps[i].Instruction = "{{secret:"+login+"}}", "Type a saved login into "+s.Into
		case s.NeedsLogin:
			steps[i].Value, steps[i].Secret = "", true
		}
	}
	return steps
}

// At is the place in t.Steps of the step that an action's number names, the last one when an action made two (a text and its Enter); -1 when
// it names none.
func (t Test) At(number int) int {
	for i := len(t.Steps) - 1; i >= 0; i-- {
		for _, n := range t.Steps[i].Actions {
			if n == number {
				return i
			}
		}
	}
	return -1
}
