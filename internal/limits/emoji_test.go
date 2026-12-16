package limits

import (
	"errors"
	"testing"

	"github.com/DigitalTolk/ex/internal/apperr"
)

// The generated map must be there and hold the shortcodes the picker emits,
// including the names the client renames (thinking, muscle). A guard against
// the generator or the map going missing.
func TestStandardEmoji(t *testing.T) {
	if len(standardEmoji) < 1000 {
		t.Fatalf("standard emoji map has %d entries, want a full set (regenerate with scripts/build-emoji-data.mjs)", len(standardEmoji))
	}
	for name, want := range map[string]string{"smile": "😄", "thumbsup": "👍", "tada": "🎉", "thinking": "🤔", "muscle": "💪", "goose": "🪿"} {
		if got, ok := StandardEmoji(name); !ok || got != want {
			t.Errorf("StandardEmoji(%q) = %q, %v; want %q", name, got, ok, want)
		}
	}
	if got, ok := StandardEmoji("party_parrot"); ok {
		t.Errorf("StandardEmoji(party_parrot) = %q, want none", got)
	}
}

func TestValidateEmojiName(t *testing.T) {
	for _, name := range []string{"party_parrot", "thumbs_up", "a", "+1", "test-1", "abcdefghijklmnopqrstuvwxyz12345_", "skin-tone-6"} {
		if err := ValidateEmojiName(name); err != nil {
			t.Errorf("ValidateEmojiName(%q) unexpected err: %v", name, err)
		}
	}
	for _, name := range []string{"", "with space", "with.dot", "way_too_long_emoji_name_that_exceeds_the_max_limit", "name!", "MIXEDcase", string(rune(0xFF))} {
		if err := ValidateEmojiName(name); !errors.Is(err, apperr.ErrValidation) {
			t.Errorf("ValidateEmojiName(%q) = %v, want a validation error", name, err)
		}
	}
	// A standard emoji's name, the names the client renames, and the
	// skin-tone suffixes are all taken.
	for _, name := range []string{"smile", "thumbsup", "thinking", "goose", "skin-tone-1", "skin-tone-5"} {
		msg, ok := apperr.Message(ValidateEmojiName(name), apperr.ErrAlreadyExists)
		if !ok || msg != ":"+name+": is already a standard emoji. Pick another name." {
			t.Errorf("ValidateEmojiName(%q): message = %q (%v)", name, msg, ok)
		}
	}
}
