package main

import (
	"strings"
	"testing"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

func sample() Cooking {
	return Cooking{Title: "Der perfekte Pfannkuchen", Picture: "https://img.example/p.jpg", Servings: 2, Base: 4,
		Step: 3, Steps: 8, Text: "Den Teig 10 Minuten quellen lassen.",
		Ingredients: []string{"125 g Mehl", "2 Eier", "1 Prise Salz"}}
}

// Every page and card the add-on draws is one the device takes.
func TestScenesAreValid(t *testing.T) {
	long := sample()
	long.Title = strings.Repeat("Sehr langer Name ", 30)
	long.Text = strings.Repeat("Ein sehr langer Schritt. ", 80)
	for i := range 60 {
		long.Ingredients = append(long.Ingredients, strings.Repeat("Zutat ", i%10+1))
	}
	done := sample()
	done.Step = 0
	ended := sample()
	ended.End = "Guten Appetit!"
	bare := Cooking{Title: "Kakao", Step: 1, Steps: 2, Text: "Milch erhitzen."}
	for name, c := range map[string]Cooking{"sample": sample(), "long": long, "done": done, "ended": ended, "bare": bare} {
		for _, pic := range []bool{true, false} {
			if err := api.ValidScene(api.OnPage, Page(c, wordsFor("de"), pic), nil); err != nil {
				t.Errorf("%s page (picture %v): %v", name, pic, err)
			}
		}
		if err := api.ValidScene(api.OnCard, Card(c, wordsFor("en")), nil); err != nil {
			t.Errorf("%s card: %v", name, err)
		}
	}
}

func find(b api.Block, id string) (api.Block, bool) {
	if b.ID == id {
		return b, true
	}
	for _, c := range b.Children {
		if f, ok := find(c, id); ok {
			return f, true
		}
	}
	return api.Block{}, false
}

// The page says where the cook is, and carries the buttons and the servings a tap sends back.
func TestPageSaysTheStep(t *testing.T) {
	p := Page(sample(), wordsFor("de"), true)
	if b, _ := find(p, "position"); b.Text != "Schritt 3 von 8" {
		t.Errorf("position = %q", b.Text)
	}
	if b, _ := find(p, "step"); b.Text != "Den Teig 10 Minuten quellen lassen." {
		t.Errorf("step = %q", b.Text)
	}
	for _, id := range []string{idNext, idEnd, idBack, idServings} {
		if _, ok := find(p, id); !ok {
			t.Errorf("no %s on the page", id)
		}
	}
	for id, icon := range map[string]string{idBack: "mdi:chevron-left", idEnd: "mdi:stop", idNext: "mdi:chevron-right"} {
		if b, _ := find(p, id); b.Label != "" || b.Icon != icon {
			t.Errorf("%s = %q %q, want only the icon %s", id, b.Label, b.Icon, icon)
		}
	}
	if b, _ := find(p, idServings); b.Value == nil || *b.Value != 2 {
		t.Errorf("servings = %v", b.Value)
	}
	if b, _ := find(Page(sample(), wordsFor("en"), true), "position"); b.Text != "Step 3 of 8" {
		t.Errorf("English position = %q", b.Text)
	}
}

// The page takes the whole height of a larger screen: a column at the root holding the row with a
// weight; the step takes the room above the buttons, and the picture comes under the ingredients,
// sharing the room left (decision 13 of Mira's spec).
func TestPageFillsTheScreen(t *testing.T) {
	p := Page(sample(), wordsFor("de"), true)
	if p.Type != api.BlockColumn || len(p.Children) != 1 || p.Children[0].Type != api.BlockRow || p.Children[0].Weight != 1 {
		t.Fatalf("root = %s with %d children", p.Type, len(p.Children))
	}
	if b, _ := find(p, "step"); b.Weight != 1 {
		t.Errorf("step weight = %v", b.Weight)
	}
	right := p.Children[0].Children[1].Children
	last := right[len(right)-1]
	if last.Type != api.BlockImage || last.Weight != 1 || last.Fit != "contain" || right[len(right)-2].Type != api.BlockList {
		t.Errorf("right column ends with %s (weight %v, fit %q) after %s", last.Type, last.Weight, last.Fit, right[len(right)-2].Type)
	}
}

func TestCookingOfArgs(t *testing.T) {
	c := cookingOf(map[string]any{"title": "Kakao", "step": float64(2), "steps": float64(5), "servings": float64(3),
		"ingredients": "500 ml Milch\n2 EL Kakao\n"})
	if c.Title != "Kakao" || c.Step != 2 || c.Steps != 5 || c.Servings != 3 || len(c.Ingredients) != 2 {
		t.Errorf("cookingOf = %+v", c)
	}
}

// The hourglass patched onto a tapped button lands on that button and no other (Mira's spec, decision
// 16): the device replaces the block with the button's id.
func TestTheHourglassLandsOnTheTappedButton(t *testing.T) {
	for _, id := range []string{idBack, idEnd, idNext} {
		p := Page(sample(), wordsFor("de"), true)
		out, found, err := p.Patched(id, api.Button(id, "", iconWaiting))
		if err != nil || !found {
			t.Fatalf("%s: found %v, %v", id, found, err)
		}
		for _, other := range []string{idBack, idEnd, idNext} {
			b, _ := find(out, other)
			if waiting := b.Icon == iconWaiting; waiting != (other == id) {
				t.Errorf("tapped %s: %s has %q", id, other, b.Icon)
			}
		}
	}
}
