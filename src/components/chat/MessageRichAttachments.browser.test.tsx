import { describe, expect, it } from 'vitest';
import { render } from 'vitest-browser-react';
import { MessageRichAttachments } from './MessageRichAttachments';

// The card's outline is CSS (.card-outline in index.css), so only a real
// browser can say what it paints.
describe('a webhook card in a real browser', () => {
  const card = () => getComputedStyle(document.querySelector('[data-testid="message-rich-attachment"]') as HTMLElement);

  it("runs a coloured card's colour down its left side, far along the top and a short way along the bottom, with no fade", async () => {
    await render(<MessageRichAttachments attachments={[{ color: 'danger', title: 'bastion went down' }]} />);
    const s = card();
    for (const width of [s.borderLeftWidth, s.borderTopWidth, s.borderRightWidth, s.borderBottomWidth]) {
      expect(width).toBe('2px');
    }
    // Four flat layers: the surface, the top arm, the left edge with its
    // corner, the border. Each is one colour from end to end, so nothing fades.
    const layers = [...s.backgroundImage.matchAll(/linear-gradient\((.+?\)), (.+?\))\)/g)];
    expect(layers).toHaveLength(4);
    for (const [, from, to] of layers) expect(from).toBe(to);
    // Long along the top, short along the bottom; the rest of the
    // border is another colour.
    expect(s.backgroundSize.startsWith('auto, min(36%, 240px) 50%, 48px 100%')).toBe(true);
    expect(layers[1][1]).toBe(layers[2][1]);
    expect(layers[1][1]).not.toBe(layers[3][1]);
  });

  it("draws the mark in the card's loud status hue and fills the icon with it, glyph cut out", async () => {
    await render(<MessageRichAttachments attachments={[{ color: 'danger', title: 'bastion went down' }]} />);
    const s = card();
    const mark = [...s.backgroundImage.matchAll(/linear-gradient\((.+?\)), /g)][1][1];
    // --card-mark-red in the light theme: #D1003F, not the text tone.
    expect(mark).toBe('rgb(209, 0, 63)');
    const icon = getComputedStyle(document.querySelector('[data-testid="card-status-icon"]') as SVGElement);
    expect(icon.fill).toBe(mark);
    expect(icon.stroke).toBe(getComputedStyle(document.body).backgroundColor);
  });

  it('gives a card with no colour the ordinary border and no corner mark', async () => {
    await render(<MessageRichAttachments attachments={[{ title: 'Nightly report' }]} />);
    const s = card();
    expect(s.borderTopWidth).toBe('2px');
    expect(s.backgroundImage).toBe('none');
  });
});
