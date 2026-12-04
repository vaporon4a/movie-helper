package content

import (
	"github.com/vaporon4a/movie-helper/internal/clubreminder"
	"testing"
)

func TestRoastRotationAndQuality(t *testing.T) {
	var history []clubreminder.Text
	for i := range len(roastFormats) {
		f := nextRoastFormat(history)
		for _, old := range history {
			if old.Tone == f {
				t.Fatalf("format repeated at %d", i)
			}
		}
		history = append([]clubreminder.Text{{Tone: f}}, history...)
	}
	const joke = "Киноклуб продлил кастинг на роль кнопки воспроизведения."
	if !validRoast(joke, nil) || validRoast(joke+"想吃", nil) || validRoast(joke, []clubreminder.Text{{Body: joke}}) {
		t.Fatal("invalid editorial filter")
	}
}
