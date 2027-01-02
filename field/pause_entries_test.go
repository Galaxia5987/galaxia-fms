package field

import (
	"encoding/json"
	"github.com/DavidMasin/galaxia-fms/model"
	"github.com/stretchr/testify/assert"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// newGameSource returns the definition that the button New game of the game editor starts from.
func newGameSource(t *testing.T, id string) string {
	script, err := os.ReadFile(filepath.Join(model.BaseDir, "static", "js", "setup_games.js"))
	assert.Nil(t, err)
	template := regexp.MustCompile(`(?s)newGameTemplate = function.*?return \[\n(.*?),\n  \]\.join`).FindSubmatch(script)
	if !assert.NotNil(t, template) {
		t.FailNow()
	}
	list := strings.NewReplacer(`" + id`, id+`"`, `" + name`, `New Game"`).Replace(string(template[1]))
	var lines []string
	if err = json.Unmarshal([]byte("["+list+"]"), &lines); !assert.Nil(t, err) {
		t.FailNow()
	}
	return strings.Join(lines, "\n")
}

// A scorer is often a moment behind. What the last phase scored and a scorer enters in the pause after it must earn
// what it earned in that phase, in every game that Galaxia brings or starts somebody off with.
func TestEntriesInThePauseEarnPoints(t *testing.T) {
	for _, tc := range []struct {
		name    string
		game    string
		element string
		seconds float64
		pause   string
		credit  string
		points  float64
	}{
		{"Ball Count", "ball-count", "balls", 16, "pause", "auto", 2},
		{"New game", "new-game", "goals", 16, "pause", "auto", 2},
		{"Rebuilt-style", "rebuilt-style", "fuel", 21, "pause", "auto", 1},
		{"Reefscape", "reefscape", "processor", 16, "pause", "", 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			arena := setupTestArena(t)
			if tc.game == "new-game" {
				writeGame(t, arena, useScratchGames(t, arena), tc.game, newGameSource(t, tc.game))
			}
			selectGame(t, arena, tc.game, nil)
			startTestMatch(t, arena)
			runMatchTo(arena, tc.seconds)
			assert.Equal(t, tc.pause, arena.CurrentPhase().ID)

			change := apply(t, arena, count("red", tc.element, testScorer))
			assert.Equal(t, tc.credit, change.Bucket)
			assert.Equal(t, tc.points, allianceScore(arena, "red"))
		})
	}
}
