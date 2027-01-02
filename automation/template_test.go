package automation

import (
	"github.com/DavidMasin/galaxia-fms/device"
	"github.com/DavidMasin/galaxia-fms/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

var templateAnswers = map[string]string{
	"output": "box/lamp", "input": "box/home", "switch": "box/home", "button": "box/button", "sound": "warning",
	"event": "phase.teleop.start", "alliance": "red",
}

// Every ready-made automation makes something without mistakes, in a dry run too.
func TestTemplates(t *testing.T) {
	templates, err := Templates()
	require.Nil(t, err)
	assert.GreaterOrEqual(t, len(templates), 16)
	manifests := map[string]*device.Manifest{"box": testManifest()}
	words := Describer{Game: model.TestGame("ball-count"), Manifests: manifests, DeviceNames: map[string]string{
		"box": `Tal's "big" {box}`,
	}}
	env := Environment{Game: words.Game, Stations: testStations, Manifests: manifests}
	for _, template := range templates {
		t.Run(template.ID, func(t *testing.T) {
			answers := make(map[string]string)
			for _, field := range template.Fields {
				answers[field.ID] = templateAnswers[field.ID]
			}
			if template.Moving != "" {
				answers[template.Moving] = "box/motor"
			}
			config, err := template.Fill(answers, words)
			require.Nil(t, err)
			assert.Empty(t, Validate(config, env))
			assert.NotEmpty(t, template.Description)
			assert.NotZero(t, len(config.Automations)+len(config.Checks))
			result, err := DryRun{
				Game: words.Game, Stations: testStations, Manifests: manifests, Config: config, PressAll: true,
			}.Run()
			require.Nil(t, err)
			assert.Empty(t, result.Problems)
			if template.ID != "back-to-start" { // Its switch is pressed only for a moment here.
				assert.NotContains(t, result.text(), "the longest it may")
			}

			for _, field := range template.Fields {
				if !field.Optional && field.Default == "" {
					delete(answers, field.ID)
					_, err = template.Fill(answers, words)
					assert.NotNil(t, err, "without %s", field.ID)
					break
				}
			}
		})
	}
}

func TestAddTemplate(t *testing.T) {
	h := newHarness(t)
	add := func(id string, answers map[string]string) ([]string, error) {
		ids, _, err := h.engine.AddTemplate(h.game, model.DefaultFieldProfile, id, answers)
		return ids, err
	}
	answers := map[string]string{"output": "box/motor", "switch": "box/home", "seconds": "4"}
	ids, err := add("back-to-start", answers)
	require.Nil(t, err)
	assert.Equal(t, []string{"back"}, ids)
	answers["seconds"] = "30"
	ids, err = add("back-to-start", answers)
	require.Nil(t, err)
	assert.Equal(t, []string{"back-2"}, ids)
	parts := h.devices.MovingParts()
	require.Len(t, parts, 1)
	assert.EqualValues(t, 4000, parts[0].MaxOnMs, "how a part is guarded is not changed by adding another automation")

	for _, wrong := range []map[string]string{
		{"output": "box/motor", "switch": "box/lamp"}, {"output": "box/strip", "switch": "box/home"},
		{"output": "box/motor", "switch": "box/home", "seconds": "0"},
		{"output": "box/motor\" }", "switch": "box/home"},
	} {
		_, err = add("back-to-start", wrong)
		assert.NotNil(t, err, "%v", wrong)
	}
}

// The ready-made automations move a part for the seconds asked for, and end as done.
func TestTemplatesMoveForTheirSeconds(t *testing.T) {
	h := newHarness(t)
	for _, id := range []string{"move-at-moment", "button-moves"} {
		answers := map[string]string{"output": "box/motor", "button": "box/button", "event": "match.start"}
		h.load("automations: []")
		_, _, err := h.engine.AddTemplate(h.game, model.DefaultFieldProfile, id, answers)
		require.Nil(t, err)
		h.tick()
		require.Nil(t, h.box.SetInput("button", 1.0))
		h.tick("match.start")
		require.True(t, h.on("motor"), id)
		for range 100 {
			h.tick()
		}
		assert.False(t, h.on("motor"), id)
		assert.Equal(t, LogDone, h.engine.Log(1)[0].Kind, "%s: %s", id, h.engine.Log(1)[0].Text)
		require.Nil(t, h.box.SetInput("button", 0.0))
	}
}

// A part that its board turned off early, because the FMS was held up, did not do what its step says.
func TestHeldUpBeforeTheLongestTime(t *testing.T) {
	h := newHarness(t)
	h.load(`
automations:
  - id: gate
    when: { event: match.start }
    steps: [{ output: box/motor, level: "1", for: 3 }, { output: box/lamp, level: "1", for: 1 }]
moving_parts: [{ output: box/motor, max_on: 3 }]
`)
	h.tick("match.start")
	for range 30 {
		h.tick()
	}
	require.True(t, h.on("motor"))
	h.now = h.now.Add(2 * time.Second)
	h.tick()
	assert.False(t, h.on("motor"))
	assert.False(t, h.on("lamp"))
	assert.Equal(t, LogFailed, h.engine.Log(1)[0].Kind)
}
