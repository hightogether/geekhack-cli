package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/hightogether/geekhack-cli/internal/model"
	"github.com/hightogether/geekhack-cli/internal/newtopics"
	"github.com/hightogether/geekhack-cli/internal/ui"
)

func TestPrintNew(t *testing.T) {
	topic := model.NewTopic{Title: "A keyboard", Author: "maker", MovedHere: true,
		CreatedAt: time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC), URL: "https://geekhack.org/index.php?topic=1.0"}
	const checked = "2026-01-01T10:00:00Z"
	var out strings.Builder
	err := printNew(&out, ui.Style{}, newReport{Boards: []newtopics.Result{
		{Name: "Group Buys", LastChecked: checked, Topics: []model.NewTopic{topic}, MayHaveMissed: true, URL: "board-address"},
		{Name: "Interest Checks", LastChecked: checked},
	}})
	if err != nil {
		t.Fatal(err)
	}
	want := `Group Buys: 1 new thread since 2026-01-01 10:00 UTC
  A keyboard
    maker · 2026-01-02 (moved here)
    https://geekhack.org/index.php?topic=1.0
WARNING: more threads were created since 2026-01-01 10:00 UTC than the forum lists, so some were not shown:
  board-address

Interest Checks: no new threads since 2026-01-01 10:00 UTC.
`
	if out.String() != want {
		t.Errorf("got %q", out.String())
	}
}
