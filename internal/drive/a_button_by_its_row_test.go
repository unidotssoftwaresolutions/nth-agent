package drive

import (
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/teststeps"
)

// A STEP THAT FINDS WHAT IT TOUCHES ONLY BY ITS PLACE among others named like it says so in test_steps, in one line: what may happen on another
// device, then what makes the step sure. A step found by its row's text says nothing more.
func TestAStepFoundByItsPlaceSaysSo(t *testing.T) {
	steps := func(placed ...int) teststeps.Test {
		test := teststeps.Test{App: "com.example.shop-demo", Opened: true, Noun: "simulator"}
		for i, n := range []int{3, 5, 7} {
			s := teststeps.Step{Order: i + 1, Kind: "tap", Instruction: "Tap the Add button of Tray 2" + string(rune('0'+i)), Actions: []int{n}}
			for _, p := range placed {
				if p == n {
					s.Instruction, s.ByPlace = "Tap the Add button", true
				}
			}
			test.Steps = append(test.Steps, s)
		}
		return test
	}
	for _, c := range []struct {
		test teststeps.Test
		want string
	}{
		{steps(), `A test of com.example.shop-demo, 3 steps:
 3  Tap the Add button of Tray 20
 5  Tap the Add button of Tray 21
 7  Tap the Add button of Tray 22
It checks nothing yet. Give save_test a text the screen should show.`},
		{steps(5), `A test of com.example.shop-demo, 3 steps:
 3  Tap the Add button of Tray 20
 5  Tap the Add button
 7  Tap the Add button of Tray 22
Step 5 finds what it touches only by its place among others like it, so on another simulator it may touch another one: give that element a name of its own in the app.
It checks nothing yet. Give save_test a text the screen should show.`},
		{steps(3, 7), `A test of com.example.shop-demo, 3 steps:
 3  Tap the Add button
 5  Tap the Add button of Tray 21
 7  Tap the Add button
Steps 3 and 7 find what they touch only by its place among others like it, so on another simulator they may touch other ones: give those elements names of their own in the app.
It checks nothing yet. Give save_test a text the screen should show.`},
	} {
		if got := testWords(c.test); got != c.want {
			t.Errorf("test_steps says\n%s\nwant\n%s", got, c.want)
		}
	}
}
