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
	for id, icon := range map[string]string{idBack: "mdi:chevron-left", idEnd: "mdi:close", idNext: "mdi:chevron-right"} {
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

func TestCookingOfArgs(t *testing.T) {
	c := cookingOf(map[string]any{"title": "Kakao", "step": float64(2), "steps": float64(5), "servings": float64(3),
		"ingredients": "500 ml Milch\n2 EL Kakao\n"})
	if c.Title != "Kakao" || c.Step != 2 || c.Steps != 5 || c.Servings != 3 || len(c.Ingredients) != 2 {
		t.Errorf("cookingOf = %+v", c)
	}
}
