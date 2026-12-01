import { describe, expect, it } from 'vitest';
import { render } from 'vitest-browser-react';
import { MessageRichAttachments } from './MessageRichAttachments';

// The card's outline is CSS (.card-outline in index.css), so only a real
// browser can say what it paints.
describe('a webhook card in a real browser', () => {
  const card = () => getComputedStyle(document.querySelector('[data-testid="message-rich-attachment"]') as HTMLElement);

  it("runs a coloured card's colour along the top and down its left side in a 3px line, fading out", async () => {
    await render(<MessageRichAttachments attachments={[{ color: 'danger', title: 'bastion went down' }]} />);
    const s = card();
    for (const width of [s.borderLeftWidth, s.borderTopWidth, s.borderRightWidth, s.borderBottomWidth]) {
      expect(width).toBe('3px');
    }
    // The surface, the top arm, the left edge, the border colour. Both arms
    // start in the card's mark hue and fade to nothing over the border.
    const layers = s.backgroundImage.split(/,\s*(?=linear-gradient)/);
    expect(layers).toHaveLength(4);
    expect(layers[1]).toMatch(/^linear-gradient\(to right, rgb\(209, 0, 63\) 30%, rgba\(0, 0, 0, 0\)\)$/);
    expect(layers[2]).toMatch(/^linear-gradient\(rgb\(209, 0, 63\) 30%, rgba\(0, 0, 0, 0\)\)$/);
    expect(s.backgroundSize.startsWith('auto, min(45%, 288px) 50%, 24px 100%')).toBe(true);
  });

  it("fills the status icon with the card's loud mark hue, glyph cut out", async () => {
    await render(<MessageRichAttachments attachments={[{ color: 'danger', title: 'bastion went down' }]} />);
    const icon = getComputedStyle(document.querySelector('[data-testid="card-status-icon"]') as SVGElement);
    // --card-mark-red in the light theme: #D1003F, not the text tone.
    expect(icon.fill).toBe('rgb(209, 0, 63)');
    expect(icon.stroke).toBe(getComputedStyle(document.body).backgroundColor);
  });

  it('gives a card with no colour the ordinary border and no corner mark', async () => {
    await render(<MessageRichAttachments attachments={[{ title: 'Nightly report' }]} />);
    const s = card();
    expect(s.borderTopWidth).toBe('2px');
    expect(s.backgroundImage).toBe('none');
  });
});
