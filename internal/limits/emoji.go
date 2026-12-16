package limits

import (
	"regexp"

	"github.com/DigitalTolk/ex/internal/apperr"
)

// emojiNamePattern is the shortcode a custom emoji may be named: what the
// client reads between the colons of :name: (src/lib/emoji-shortcodes.ts).
var emojiNamePattern = regexp.MustCompile(`^[a-z0-9_+-]{1,32}$`)

// skinToneNames are the suffixes of a toned shortcode (:wave::skin-tone-2:).
// The client draws one on its own as the skin-tone swatch, so they count as
// standard emoji too (src/lib/emoji-names.ts refuses them the same way).
var skinToneNames = map[string]bool{
	"skin-tone-1": true, "skin-tone-2": true, "skin-tone-3": true, "skin-tone-4": true, "skin-tone-5": true,
}

// StandardEmoji returns the glyph a standard emoji shortcode stands for.
func StandardEmoji(name string) (string, bool) {
	glyph, ok := standardEmoji[name]
	return glyph, ok
}

// ValidateEmojiName checks the name of a new custom emoji. Uploads and the
// history importer both call it. A standard emoji's name is refused: custom
// emoji are looked up first wherever :name: is drawn, so one with that name
// would stand in for the standard emoji in every message.
func ValidateEmojiName(name string) error {
	if !emojiNamePattern.MatchString(name) {
		return apperr.Invalid("emoji name must be 1-32 chars of [a-z0-9_+-]")
	}
	if _, standard := standardEmoji[name]; standard || skinToneNames[name] {
		return apperr.Reject(apperr.ErrAlreadyExists, ":%s: is already a standard emoji. Pick another name.", name)
	}
	return nil
}
