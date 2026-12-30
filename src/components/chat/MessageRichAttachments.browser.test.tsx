import { describe, expect, it } from 'vitest';
import { render } from 'vitest-browser-react';
import { MessageRichAttachments } from './MessageRichAttachments';

// The card's outline is CSS (.card-outline in index.css), so only a real
// browser can say what it paints.
describe('a webhook card in a real browser', () => {
  const card = () => getComputedStyle(document.querySelector('[data-testid="message-rich-attachment"]') as HTMLElement);

  it("outlines a coloured card in a 2px line that starts in its hue and fades into the border", async () => {
    await render(<MessageRichAttachments attachments={[{ color: 'danger', title: 'bastion went down' }]} />);
    const s = card();
    for (const width of [s.borderLeftWidth, s.borderTopWidth, s.borderRightWidth, s.borderBottomWidth]) {
      expect(width).toBe('2px');
    }
    // The surface, then the border: from the card's mark hue (light theme
    // --card-mark-red) at the top-left corner, diagonally into the border.
    const layers = s.backgroundImage.split(/,\s*(?=linear-gradient)/);
    expect(layers).toHaveLength(2);
    expect(layers[1]).toMatch(/^linear-gradient\(135deg, rgb\(209, 0, 63\) 0%, rgb\(\d+, \d+, \d+\) 70%\)$/);
    expect(layers[1]).not.toContain('rgb(209, 0, 63) 70%');
  });

  it("fills the status icon with the card's loud mark hue, glyph cut out", async () => {
    await render(<MessageRichAttachments attachments={[{ color: 'danger', title: 'bastion went down' }]} />);
    const icon = getComputedStyle(document.querySelector('[data-testid="card-status-icon"]') as SVGElement);
    // --card-mark-red in the light theme: #D1003F, not the text tone.
    expect(icon.fill).toBe('rgb(209, 0, 63)');
    expect(icon.stroke).toBe(getComputedStyle(document.body).backgroundColor);
  });

  // Its height used to come with the picture itself, moving the chat.
  it('keeps the space of a picture that has not loaded', async () => {
    const image_url = 'https://example.invalid/never.png';
    await render(
      <div style={{ width: 800 }}>
        <MessageRichAttachments
          attachments={[
            { title: 'Tall', image_url, image_width: 640, image_height: 640 },
            { title: 'Small', image_url, image_width: 120, image_height: 60 },
          ]}
        />
      </div>,
    );
    const sizes = Array.from(document.querySelectorAll<HTMLImageElement>('img[width]')).map((i) => [i.offsetWidth, i.offsetHeight]);
    expect(sizes).toEqual([[300, 300], [120, 60]]);
  });

  it('gives a card with no colour the ordinary border and no corner mark', async () => {
    await render(<MessageRichAttachments attachments={[{ title: 'Nightly report' }]} />);
    const s = card();
    expect(s.borderTopWidth).toBe('2px');
    expect(s.backgroundImage).toBe('none');
  });
});
