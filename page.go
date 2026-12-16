package main

import (
	"fmt"
	"strings"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// Cooking is what the cook command says: the recipe and where the cook is in it. Mira sends all of it
// with every change of the plan, so the page is drawn from it alone.
type Cooking struct {
	Title       string
	Picture     string // an http or https address; empty for none
	Servings    int    // 0 when the plan names none
	Base        int    // the recipe's own servings
	Step        int    // the current step, from 1; 0 once every step is done
	Steps       int
	Text        string // the current step's words
	Ingredients []string
	// End is the last words once cooking is over (cook_end): the page shows them alone.
	End string
}

// The ids of the blocks a tap sends back.
const (
	idNext = "next"
	idBack = "back"
	idEnd  = "end"
	// iconWaiting is on a tapped button until Mira answers (Mira's spec, decision 16).
	iconWaiting = "mdi:timer-sand"
	idServings  = "servings"
	// imageName is the recipe's picture as the add-on put it on the device.
	imageName = "recipe"
)

type words struct {
	step, of, servings, ingredients, done string
}

func wordsFor(lang string) words {
	if strings.HasPrefix(lang, "de") {
		return words{step: "Schritt", of: "von", servings: "Portionen",
			ingredients: "Zutaten", done: "Alle Schritte erledigt"}
	}
	return words{step: "Step", of: "of", servings: "Servings",
		ingredients: "Ingredients", done: "Every step done"}
}

// cut keeps s within n characters, ending with an ellipsis when it was longer.
func cut(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n-1]) + "…"
}

func (c Cooking) position(w words) string {
	if c.Step <= 0 {
		return w.done
	}
	return fmt.Sprintf("%s %d %s %d", w.step, c.Step, w.of, c.Steps)
}

// Page is the cooking page: the step on the left with Back, End and Next at the bottom, the servings,
// the ingredients and the picture on the right. hasPicture says whether the picture was put.
func Page(c Cooking, w words, hasPicture bool) api.Block {
	if c.End != "" {
		return api.Column(
			api.Block{Type: api.BlockText, Text: cut(c.Title, 200), Size: api.SizeBody, Bold: true, MaxLines: 2},
			api.Block{Type: api.BlockText, Text: cut(c.End, 200), Size: api.SizeHuge, MaxLines: 3},
		)
	}
	left := []api.Block{
		// The page is on the whole screen (screen.full): the recipe's name is its title line, in place of
		// a name bar that only said "Mira".
		{Type: api.BlockText, Text: cut(c.Title, 200), Size: api.SizeBody, Bold: true, MaxLines: 2},
		{Type: api.BlockText, ID: "position", Text: c.position(w), Size: api.SizeSmall, MaxLines: 1},
	}
	step := c.Text
	if c.Step <= 0 {
		step = w.done
	}
	left = append(left, api.Block{Type: api.BlockText, ID: "step", Text: cut(step, 1000), Size: api.SizeTitle, MaxLines: 6, Weight: 1})
	if c.Steps > 0 {
		done := float64(c.Steps)
		if c.Step > 0 {
			done = float64(c.Step - 1)
		}
		v := done / float64(c.Steps)
		left = append(left, api.Block{Type: api.BlockProgress, ID: "progress", Value: &v})
	}
	// Icons only: three labels beside the picture do not fit a Show 5 and were cut to "…".
	back := api.Button(idBack, "", "mdi:chevron-left")
	next := api.Button(idNext, "", "mdi:chevron-right")
	end := api.Button(idEnd, "", "mdi:stop")
	spacer := func() api.Block {
		s := api.Spacer()
		s.Weight = 1
		return s
	}
	left = append(left, api.Row(back, spacer(), end, spacer(), next))

	// The servings come first, the picture under them: on the whole screen the device draws its × in the
	// top right corner, over whatever is there.
	var right []api.Block
	if c.Servings > 0 {
		s := api.Stepper(idServings, w.servings, float64(c.Servings), 1, 20, 1, "")
		s.Size = api.SizeSmall
		// At its own width, the room after it left free: the device's × sits at the right end of this
		// line.
		right = append(right, api.Row(s, spacer()))
	}
	if len(c.Ingredients) > 0 {
		var items []api.Block
		for _, line := range c.Ingredients {
			if line = strings.TrimSpace(line); line != "" {
				items = append(items, api.Block{Type: api.BlockText, Text: cut(line, 200), Size: api.SizeSmall})
			}
		}
		if len(items) > 0 {
			right = append(right, api.Block{Type: api.BlockList, Spacing: "small", Weight: 1,
				Sections: []api.Section{{Heading: w.ingredients, Items: items}}})
		}
	}
	if hasPicture {
		// Under the ingredients, in the room left: as much of it as a larger screen (a Show 8) has. A list
		// in a column always shares by weight (1), so the picture shares the room with it equally.
		img := api.ImageNamed(imageName)
		img.Fit = "contain"
		img.Weight = 1
		right = append(right, img)
	}
	leftCol := api.Column(left...)
	leftCol.Weight = 3
	leftCol.Spacing = "small"
	if len(right) == 0 {
		leftCol.Weight = 0
		return leftCol
	}
	rightCol := api.Column(right...)
	rightCol.Weight = 2
	rightCol.Spacing = "small"
	row := api.Row(leftCol, rightCol)
	row.Spacing = "large"
	// The device gives the whole height only to a column at the root; a row there is as tall as its
	// words and hung at the top of a larger screen. In a column with a weight it takes the whole height,
	// and the step (its weight) takes the room above Back, End and Next, which sit at the bottom edge.
	row.Weight = 1
	return api.Column(row)
}

// Card is the card over the clock: the recipe and the current step, for a glance from across the
// kitchen once the page is put away.
func Card(c Cooking, w words) api.Block {
	line := c.position(w)
	if c.End != "" {
		line = c.End
	} else if c.Step > 0 && c.Text != "" {
		line += ": " + c.Text
	}
	return api.Column(
		api.Block{Type: api.BlockText, Text: cut(c.Title, 100), Size: api.SizeSmall, Bold: true, MaxLines: 1},
		api.Block{Type: api.BlockText, Text: cut(line, 190), MaxLines: 2},
	)
}
