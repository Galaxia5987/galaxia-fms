package kits

import (
	"github.com/DavidMasin/galaxia-fms/automation"
	"github.com/DavidMasin/galaxia-fms/device"
	"github.com/DavidMasin/galaxia-fms/fieldctl"
	"github.com/DavidMasin/galaxia-fms/gamedef"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"regexp"
	"testing"
)

// What a kit tells its builder to choose in the FMS has to be there, under that name.
func TestKitsNameWhatExists(t *testing.T) {
	recipes, automations := make(map[string]bool), make(map[string]bool)
	templates, err := automation.Templates()
	require.Nil(t, err)
	for _, template := range templates {
		recipes[template.ID], automations[template.Title] = true, true
	}
	fieldRecipes, problems := fieldctl.LoadRecipes("")
	require.Empty(t, problems)
	for _, recipe := range fieldRecipes {
		recipes[recipe.Id] = true
	}
	// A game offers only the jobs it has elements for, so this one has an element of every type.
	game := &gamedef.Game{}
	for _, kind := range []string{
		gamedef.TypeCounter, gamedef.TypeBoolean, gamedef.TypeEnum, gamedef.TypeTimer, gamedef.TypeNumber,
	} {
		game.Elements = append(game.Elements, &gamedef.Element{
			ID: kind, Type: kind, Options: []*gamedef.Option{{ID: "one"}},
		})
	}

	automationName := regexp.MustCompile(`automation "([^"]+)"`)
	jobName := regexp.MustCompile(`job "([^"]+)"`)
	named := 0
	for _, kit := range All() {
		for _, recipe := range kit.Recipes {
			assert.True(t, recipes[recipe], "%s: there is no recipe or automation %q", kit.ID, recipe)
		}
		titles := make(map[string]bool)
		for _, board := range kit.Boards {
			config := kit.Config(board, true)
			if len(config.Parts) == 0 {
				continue
			}
			config.ID = kit.ID
			manifest, err := device.ParseManifest(config.Manifest("1.0.0"))
			require.Nil(t, err, kit.ID)
			for _, channel := range manifest.Channels {
				ids := make(map[string]bool)
				jobs, err := device.JobsFor(manifest, channel.ID, device.Environment{Game: game})
				require.Nil(t, err)
				for _, job := range jobs {
					ids[job.ID], titles[job.Title] = true, true
				}
				if channel.Job != "" {
					assert.True(t, ids[channel.Job], "%s: %s cannot have the job %q", kit.ID, channel.ID, channel.Job)
				}
			}
		}
		for _, line := range append([]string{kit.Summary, kit.WithoutFMS}, kit.Build...) {
			for _, match := range automationName.FindAllStringSubmatch(line, -1) {
				named++
				assert.True(t, automations[match[1]], "%s: there is no automation %q", kit.ID, match[1])
			}
			for _, match := range jobName.FindAllStringSubmatch(line, -1) {
				named++
				assert.True(t, titles[match[1]], "%s: none of its parts can have the job %q", kit.ID, match[1])
			}
		}
	}
	assert.GreaterOrEqual(t, named, 4)
}
