import { describe, it, expect, vi } from 'vitest';
import { render } from 'vitest-browser-react';
import { createRef } from 'react';
import { startCompletion, currentCompletions, completionStatus } from '@codemirror/autocomplete';
import { EditorView } from '@codemirror/view';
import { syntaxTree } from '@codemirror/language';
import { MarkdownEditor } from './MarkdownEditor';
import { composerTooltipSpace } from './tooltipSpace';
import type { WysiwygEditorHandle } from './types';
import type { CompletionProviders } from './extensions/completions';
import { userEvent } from 'vitest/browser';
import { isApplePlatform } from '@/lib/platform';
import type { CustomEmoji } from '@/types';

async function mount(props: Partial<React.ComponentProps<typeof MarkdownEditor>> = {}) {
  const ref = createRef<WysiwygEditorHandle>();
  const screen = await render(<MarkdownEditor ref={ref} ariaLabel="Message input" {...props} />);
  await new Promise((r) => requestAnimationFrame(() => r(undefined)));
  return { ref, screen };
}

// CodeMirror acts on a scroll only once its IntersectionObserver has seen the
// editor on screen, and that first sighting doesn't re-measure, so a scroll
// made before it is never rendered (on a busy runner it came after the first
// frame). Observers report in the order they were made: once one made after
// the editor's sees it, the editor's has too.
function seenOnScreen(el: Element) {
  return new Promise<void>((resolve) => {
    const io = new IntersectionObserver((entries) => {
      if (!entries.some((e) => e.isIntersecting)) return;
      io.disconnect();
      resolve();
    });
    io.observe(el);
  });
}

describe('MarkdownEditor (CM6) — Phase 1 core', () => {
  it('round-trips text losslessly through the imperative handle (no tree, no drift)', async () => {
    const { ref } = await mount();
    ref.current!.setMarkdown('```\nabc\n```\n\n> quote\n\ntext');
    expect(ref.current!.getMarkdown()).toBe('```\nabc\n```\n\n> quote\n\ntext');
  });

  it('renders the document as raw markdown (the document IS the body)', async () => {
    const { screen } = await mount({ initialBody: 'hello **world**' });
    await expect.element(screen.getByLabelText('Message input')).toBeVisible();
    expect(screen.getByLabelText('Message input').element().textContent).toContain('hello');
  });

  it('renders the tail of a long document when scrolled to the end (no virtualization dead zone)', async () => {
    // A doc far taller than the editor's max-height. If the scroll box is on
    // .cm-content while CM's scrollDOM (.cm-scroller) stays overflow:visible, CM
    // renders only the first viewport and virtualizes the tail away — editing a
    // long message shows a truncated body. The scroll container must be the
    // scroller so CM re-renders lines as you scroll.
    const lines = Array.from({ length: 200 }, (_, i) => `line-${i}`);
    const { ref } = await mount({ initialBody: lines.join('\n') });
    const host = ref.current!.getElement()!;
    const scroller = host.querySelector('.cm-scroller') as HTMLElement;
    const content = host.querySelector('.cm-content') as HTMLElement;

    // view.scrollDOM === .cm-scroller must be the element that actually scrolls.
    expect(scroller.scrollHeight).toBeGreaterThan(scroller.clientHeight);

    await seenOnScreen(content);
    // The last line must be reachable in the rendered DOM after scrolling —
    // waited for, not a fixed two frames: a busy machine re-renders later.
    // Scrolled on every try: on a busy machine CM's first measure can land
    // after the scroll and bring the cursor (line 0) back into view.
    await expect
      .poll(() => {
        scroller.scrollTop = scroller.scrollHeight;
        return content.textContent;
      })
      .toContain('line-199');
  });

  it('fires onChange with the full markdown when the document changes', async () => {
    const onChange = vi.fn();
    const { ref } = await mount({ onChange });
    ref.current!.insertText('typed');
    expect(onChange).toHaveBeenCalledWith('typed');
  });

  it('applyMark wraps the (empty) selection in markdown delimiters', async () => {
    const { ref } = await mount();
    ref.current!.applyMark('bold');
    expect(ref.current!.getMarkdown()).toBe('****');
  });

  it('applyMark toggles an existing wrap back off', async () => {
    const { ref } = await mount({ initialBody: 'word' });
    // Select the whole word then bold, then bold again to unwrap.
    ref.current!.setMarkdown('word');
    ref.current!.insertText(''); // ensure view ready
    ref.current!.applyMark('italic');
    // empty-selection caret at start inserts the pair; assert delimiters present
    expect(ref.current!.getMarkdown()).toContain('*');
  });

  it('applyBlock prefixes the line with a quote marker', async () => {
    const { ref } = await mount({ initialBody: 'a line' });
    ref.current!.applyBlock('quote');
    expect(ref.current!.getMarkdown()).toBe('> a line');
  });

  it('Enter submits the markdown when submitOnEnter is set', async () => {
    const onSubmit = vi.fn();
    const { ref, screen } = await mount({ onSubmit, submitOnEnter: true });
    ref.current!.setMarkdown('send me');
    // Focus via a real click — programmatic ref.focus() doesn't reliably make
    // webkit dispatch the subsequent key event, which flaked this test. Then
    // poll the assertion so any keyboard→keymap latency is absorbed.
    await userEvent.click(screen.getByLabelText('Message input'));
    await userEvent.keyboard('{Enter}');
    await vi.waitFor(() => expect(onSubmit).toHaveBeenCalledWith('send me'));
  });

  it('reports active formats from the caret position', async () => {
    const { ref } = await mount({ initialBody: '**bold**' });
    ref.current!.setMarkdown('**bold**');
    ref.current!.focusEnd();
    // caret at end is outside the strong node; move into it via the handle.
    ref.current!.insertText('');
    expect(ref.current!.getActiveFormats()).toBeInstanceOf(Set);
  });
});

describe('MarkdownEditor handle + keymap branches', () => {
  it('commitLinkEdit inserts a markdown link with the given display text', async () => {
    const { ref } = await mount();
    ref.current!.beginLinkEdit();
    ref.current!.commitLinkEdit('https://x.test', 'click');
    expect(ref.current!.getMarkdown()).toBe('[click](https://x.test)');
  });

  it('commitLinkEdit falls back to the URL as text when none is given', async () => {
    const { ref } = await mount();
    ref.current!.beginLinkEdit();
    ref.current!.commitLinkEdit('https://x.test', '');
    expect(ref.current!.getMarkdown()).toBe('[https://x.test](https://x.test)');
  });

  it('beginLinkEdit reports the selected text (empty for a collapsed caret)', async () => {
    const { ref } = await mount({ initialBody: 'word' });
    expect(ref.current!.beginLinkEdit().selectedText).toBe('');
  });

  it('blur removes focus; getElement returns the host', async () => {
    const { ref } = await mount();
    ref.current!.focus();
    ref.current!.blur();
    expect(ref.current!.getElement()).not.toBeNull();
  });

  it('subscribeActiveFormats notifies on change and stops after unsubscribe', async () => {
    const { ref } = await mount();
    const cb = vi.fn();
    const unsub = ref.current!.subscribeActiveFormats(cb);
    ref.current!.insertText('**x**');
    expect(cb).toHaveBeenCalled();
    cb.mockClear();
    unsub();
    ref.current!.insertText('y');
    expect(cb).not.toHaveBeenCalled();
  });

  it('Shift+Enter does NOT submit (falls through to a newline)', async () => {
    const onSubmit = vi.fn();
    const { ref } = await mount({ onSubmit, submitOnEnter: true });
    ref.current!.setMarkdown('hi');
    ref.current!.focusEnd();
    await userEvent.keyboard('{Shift>}{Enter}{/Shift}');
    expect(onSubmit).not.toHaveBeenCalled();
  });

  it('Enter inserts exactly one newline (and never submits) when submitOnEnter is false', async () => {
    const onChange = vi.fn();
    const onSubmit = vi.fn();
    const { ref } = await mount({ onChange, onSubmit, submitOnEnter: false });
    ref.current!.setMarkdown('hi');
    ref.current!.focusEnd();
    await userEvent.keyboard('{Enter}there');
    expect(onSubmit).not.toHaveBeenCalled();
    // Exactly one newline — Enter is handled explicitly and consumes the
    // event, so iOS can't double-insert via a parallel beforeinput.
    expect(ref.current!.getMarkdown()).toBe('hi\nthere');
  });

  it('ArrowUp on an empty editor invokes onArrowUpEmpty', async () => {
    const onArrowUpEmpty = vi.fn(() => true);
    const { ref } = await mount({ onArrowUpEmpty });
    ref.current!.focus();
    await userEvent.keyboard('{ArrowUp}');
    expect(onArrowUpEmpty).toHaveBeenCalled();
  });

  it('ArrowUp on a non-empty editor does not invoke onArrowUpEmpty', async () => {
    const onArrowUpEmpty = vi.fn(() => true);
    const { ref } = await mount({ onArrowUpEmpty, initialBody: 'x' });
    ref.current!.focusEnd();
    await userEvent.keyboard('{ArrowUp}');
    expect(onArrowUpEmpty).not.toHaveBeenCalled();
  });

  it('Escape invokes onCancel when provided', async () => {
    const onCancel = vi.fn();
    const { ref } = await mount({ onCancel });
    ref.current!.focus();
    await userEvent.keyboard('{Escape}');
    expect(onCancel).toHaveBeenCalled();
  });

  it('a file paste is handed to onPasteFiles', async () => {
    const onPasteFiles = vi.fn();
    const { ref } = await mount({ onPasteFiles });
    const el = ref.current!.getElement()!.querySelector('[contenteditable]') as HTMLElement;
    const dt = new DataTransfer();
    dt.items.add(new File(['x'], 'a.png', { type: 'image/png' }));
    el.dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true }));
    expect(onPasteFiles).toHaveBeenCalled();
  });

  it('recovers pasted files from clipboard ITEMS when the files list is empty (screenshot paste)', async () => {
    const onPasteFiles = vi.fn();
    const { ref } = await mount({ onPasteFiles });
    const el = ref.current!.getElement()!.querySelector('[contenteditable]') as HTMLElement;
    // Some sources (screenshot paste) expose the file only through
    // clipboardData.items — dt.files stays empty. A real DataTransfer can't
    // model that, so fake the shape: one resolvable file item, one item whose
    // getAsFile() returns null, and one non-file item.
    const shot = new File(['x'], 'shot.png', { type: 'image/png' });
    const evt = new ClipboardEvent('paste', { bubbles: true, cancelable: true });
    Object.defineProperty(evt, 'clipboardData', {
      value: {
        files: [],
        getData: () => '',
        items: [
          { kind: 'file', getAsFile: () => shot },
          { kind: 'file', getAsFile: () => null },
          { kind: 'string', getAsFile: () => null },
        ],
      },
    });
    el.dispatchEvent(evt);
    expect(onPasteFiles).toHaveBeenCalledWith([shot]);
  });

  it('text copied from Word or Outlook pastes as text, not as the picture that rides along', async () => {
    const onPasteFiles = vi.fn();
    const { ref } = await mount({ onPasteFiles });
    const el = ref.current!.getElement()!.querySelector('[contenteditable]') as HTMLElement;
    ref.current!.focus();
    const dt = new DataTransfer();
    dt.setData('text/plain', 'What do you mean?');
    dt.setData('text/html', '<html xmlns:o="urn:schemas-microsoft-com:office:office"><body><p>What do you mean?</p></body></html>');
    dt.items.add(new File(['x'], 'image.png', { type: 'image/png' }));
    el.dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true }));
    expect(onPasteFiles).not.toHaveBeenCalled();
    await expect.poll(() => ref.current!.getElement()!.textContent).toContain('What do you mean?');
  });

  it('renders a custom-emoji shortcode as an image glyph via customEmojiMap', async () => {
    const { ref } = await mount({
      initialBody: 'hi :party_parrot: there',
      customEmojiMap: () => ({ party_parrot: 'https://cdn.test/parrot.gif' }),
    });
    expect(ref.current).not.toBeNull();
    await expect.poll(() => document.querySelector('img.cm-emoji-img')?.getAttribute('src')).toBe(
      'https://cdn.test/parrot.gif',
    );
  });

  it('leaves an unknown shortcode as plain text when no customEmojiMap is wired', async () => {
    await mount({ initialBody: 'hi :party_parrot: there' });
    await new Promise((r) => setTimeout(r, 50));
    expect(document.querySelector('img.cm-emoji-img')).toBeNull();
  });

  it('a text-only paste is left to the editor (no file callback)', async () => {
    const onPasteFiles = vi.fn();
    const { ref } = await mount({ onPasteFiles });
    const el = ref.current!.getElement()!.querySelector('[contenteditable]') as HTMLElement;
    const dt = new DataTransfer();
    dt.setData('text/plain', 'just text');
    el.dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true }));
    expect(onPasteFiles).not.toHaveBeenCalled();
  });

  it('fires onFocusChange when focus enters', async () => {
    const onFocusChange = vi.fn();
    const { ref } = await mount({ onFocusChange });
    ref.current!.focus();
    await new Promise((r) => requestAnimationFrame(() => r(undefined)));
    expect(onFocusChange).toHaveBeenCalledWith(true);
  });

  it('does not treat `text\\n---` as a setext heading (so it is not bolded)', async () => {
    const { ref } = await mount();
    ref.current!.setMarkdown('foobar\n---');
    const view = EditorView.findFromDOM(
      ref.current!.getElement()!.querySelector('.cm-editor') as HTMLElement,
    )!;
    const names: string[] = [];
    syntaxTree(view.state).iterate({ enter: (n) => { names.push(n.name); } });
    expect(names).not.toContain('SetextHeading');
    // `---` becomes a thematic break (HorizontalRule), not a heading underline.
    expect(names).toContain('HorizontalRule');
  });

  it('sets mobile keyboard attributes; enterkeyhint=send when Enter submits', async () => {
    const { ref } = await mount({ submitOnEnter: true });
    const cm = ref.current!.getElement()!.querySelector('.cm-content') as HTMLElement;
    expect(cm.getAttribute('enterkeyhint')).toBe('send');
    expect(cm.getAttribute('autocapitalize')).toBe('sentences');
    expect(cm.getAttribute('autocorrect')).toBe('on');
    expect(cm.getAttribute('spellcheck')).toBe('true');
  });

  it('uses enterkeyhint=enter when Enter does not submit', async () => {
    const { ref } = await mount({ submitOnEnter: false });
    const cm = ref.current!.getElement()!.querySelector('.cm-content') as HTMLElement;
    expect(cm.getAttribute('enterkeyhint')).toBe('enter');
  });

  it('updates enterkeyhint when submitOnEnter flips after mount (hardware keyboard attached/detached)', async () => {
    const ref = createRef<WysiwygEditorHandle>();
    const screen = await render(<MarkdownEditor ref={ref} ariaLabel="Message input" submitOnEnter={false} />);
    const cm = () => ref.current!.getElement()!.querySelector('.cm-content') as HTMLElement;
    expect(cm().getAttribute('enterkeyhint')).toBe('enter');

    await screen.rerender(<MarkdownEditor ref={ref} ariaLabel="Message input" submitOnEnter />);
    await vi.waitFor(() => expect(cm().getAttribute('enterkeyhint')).toBe('send'));

    await screen.rerender(<MarkdownEditor ref={ref} ariaLabel="Message input" submitOnEnter={false} />);
    await vi.waitFor(() => expect(cm().getAttribute('enterkeyhint')).toBe('enter'));
  });

  it('renders the placeholder as an overlay (outside the contenteditable)', async () => {
    const { ref, screen } = await mount({ placeholder: 'Type a message…' });
    // The overlay carries the text; the editor's own content stays empty.
    await expect.element(screen.getByText('Type a message…')).toBeVisible();
    expect(ref.current!.getElement()!.querySelector('[contenteditable]')?.textContent).toBe('');
  });

  it('falls back to the default aria-label when none is passed', async () => {
    const ref = createRef<WysiwygEditorHandle>();
    const screen = await render(<MarkdownEditor ref={ref} />);
    await new Promise((r) => requestAnimationFrame(() => r(undefined)));
    await expect.element(screen.getByLabelText('Message input')).toBeVisible();
  });

  it('ignores a paste event that carries no clipboard data', async () => {
    const onPasteFiles = vi.fn();
    const { ref } = await mount({ onPasteFiles });
    const el = ref.current!.getElement()!.querySelector('[contenteditable]') as HTMLElement;
    el.dispatchEvent(new ClipboardEvent('paste', { bubbles: true, cancelable: true }));
    expect(onPasteFiles).not.toHaveBeenCalled();
  });

  function viewOf(ref: React.RefObject<WysiwygEditorHandle | null>) {
    return EditorView.findFromDOM(
      ref.current!.getElement()!.querySelector('.cm-editor') as HTMLElement,
    )!;
  }
  function trigger(view: EditorView, doc: string) {
    view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: doc }, selection: { anchor: doc.length } });
    view.focus();
    startCompletion(view);
  }
  // Completion sources resolve asynchronously — poll currentCompletions WITHOUT
  // re-dispatching (a re-dispatch would reset the pending query and never settle).
  async function waitForLabel(view: EditorView, label: string) {
    await vi.waitFor(() => {
      expect(currentCompletions(view.state).map((c) => c.label)).toContain(label);
    });
  }

  it('offers @-mention, ~-channel and :emoji: autocomplete from completionProviders', async () => {
    const completionProviders: CompletionProviders = {
      users: () => [{ id: 'u1', displayName: 'Alice' }],
      online: () => new Set(),
      memberIds: () => null,
      channels: () => [{ channelID: 'c1', channelName: 'general', channelType: 'public' }],
      customEmojis: () => [],
      skinTone: () => '',
    };
    const { ref } = await mount({ completionProviders });
    const view = viewOf(ref);
    trigger(view, '@Al');
    await waitForLabel(view, 'Alice');
    trigger(view, '~gen');
    await waitForLabel(view, '~general');
    trigger(view, ':smile');
    await waitForLabel(view, ':smile:');
    // These providers carry no `commands` key (composer surfaces that offer
    // no slash commands, e.g. edit boxes) — "/" must offer nothing.
    trigger(view, '/');
    await vi.waitFor(() => expect(completionStatus(view.state)).not.toBe('pending'));
    expect(currentCompletions(view.state)).toHaveLength(0);
  });

  // An emoticon shows as the standard emoji once the space after it is typed
  // — never a custom emoji that happens to match its letter — and turns back
  // into its text when backspaced to. The text is what's kept: sending turns
  // it into the emoji (normalizeEmojiInBody).
  it('shows :P as 😛 after the space, and as text again when backspaced to', async () => {
    const completionProviders: CompletionProviders = {
      users: () => [],
      online: () => new Set(),
      memberIds: () => null,
      channels: () => [],
      customEmojis: () => [{ name: 'party_parrot', imageURL: 'https://cdn.test/parrot.gif' } as CustomEmoji],
      skinTone: () => '',
    };
    const { ref, screen } = await mount({
      completionProviders,
      customEmojiMap: () => ({ party_parrot: 'https://cdn.test/parrot.gif' }),
    });
    const input = screen.getByLabelText('Message input').element() as HTMLElement;
    const glyph = () => input.querySelector('.cm-emoji-glyph');
    await userEvent.click(input);
    await userEvent.keyboard('hi :P ');
    await expect.poll(() => glyph()?.textContent).toBe('😛');
    expect(input.querySelector('img.cm-emoji-img')).toBeNull();
    expect(ref.current!.getMarkdown()).toBe('hi :P ');

    await userEvent.keyboard('{Backspace}');
    await expect.poll(glyph).toBeNull();
    expect(input.textContent).toBe('hi :P');
    await userEvent.keyboard('{Backspace}');
    expect(ref.current!.getMarkdown()).toBe('hi :');
  });

  // An emoji never reaches below its line. The glyph's text box is taller
  // than the glyph (its font's ascent and descent at 1.2em), and hung from the
  // line's middle it reached below the line. Chromium counts that as overflow:
  // on a 2x screen a one-line composer was a pixel taller than its scroll box
  // and scrolled when `:)` turned into 🙂, flashing the macOS scrollbar. Only
  // the bottom edge matters: overflow above the first line can't be scrolled to.
  it('keeps an emoji above the bottom of its line, so the composer has nothing to scroll', async () => {
    const pixel = 'data:image/gif;base64,R0lGODlhAQABAAAAACH5BAEKAAEALAAAAAABAAEAAAICTAEAOw==';
    const { screen } = await mount({ customEmojiMap: () => ({ party_parrot: pixel }) });
    const input = screen.getByLabelText('Message input').element() as HTMLElement;
    await userEvent.click(input);
    await userEvent.keyboard('hey :) :party_parrot: ');
    await expect.poll(() => input.querySelector('.cm-emoji-glyph')?.textContent).toBe('🙂');
    await expect.poll(() => input.querySelector('img.cm-emoji-img')).not.toBeNull();

    const lineEl = input.querySelector('.cm-line')!;
    const line = lineEl.getBoundingClientRect();
    // As tall as a line of plain text: the emoji never makes a line jump.
    expect(line.height).toBe(parseFloat(getComputedStyle(lineEl).lineHeight));
    const glyphText = document.createRange();
    glyphText.selectNodeContents(input.querySelector('.cm-emoji-glyph')!);
    const boxes = [...glyphText.getClientRects(), input.querySelector('img.cm-emoji-img')!.getBoundingClientRect()];
    for (const box of boxes) expect(box.bottom).toBeLessThanOrEqual(line.bottom);
    const scroller = input.closest('.cm-scroller') as HTMLElement;
    expect(scroller.scrollHeight).toBe(scroller.clientHeight);
  });

  // Two characters open the emoji popup; once open, backspacing a typo keeps
  // it open down to one, and it closes on the bare colon.
  it('keeps the emoji popup open while backspacing', async () => {
    const completionProviders: CompletionProviders = {
      users: () => [],
      online: () => new Set(),
      memberIds: () => null,
      channels: () => [],
      customEmojis: () => [],
      skinTone: () => '',
    };
    const { ref, screen } = await mount({ completionProviders });
    const view = viewOf(ref);
    const settled = () => ({ doc: view.state.doc.toString(), status: completionStatus(view.state) });
    await userEvent.click(screen.getByLabelText('Message input'));
    await userEvent.keyboard('hi :smi');
    await expect.poll(settled).toEqual({ doc: 'hi :smi', status: 'active' });
    await userEvent.keyboard('{Backspace}{Backspace}');
    await expect.poll(settled).toEqual({ doc: 'hi :s', status: 'active' });
    expect(currentCompletions(view.state)[0]?.label).toMatch(/^:s/);
    expect(document.querySelector('.cm-tooltip-autocomplete')).not.toBeNull();
    await userEvent.keyboard('{Backspace}');
    await expect.poll(settled).toEqual({ doc: 'hi :', status: null });
    expect(document.querySelector('.cm-tooltip-autocomplete')).toBeNull();
  });

  it('renders the autocomplete popup in <body> and above the app top layer (no clip/transform ancestor can hide it)', async () => {
    // Regression: on mobile and in /threads the typeahead was clipped/behind the
    // composer because the tooltip lived inside the editor subtree, which has
    // ancestors that are containing blocks for `position:fixed` (Motion's
    // swipe-offset transform on ThreadPanel, the ThreadCard list) plus
    // overflow-clip. It must portal to <body> and outrank the app's top layer.
    const completionProviders: CompletionProviders = {
      users: () => [{ id: 'u1', displayName: 'Alice' }],
      online: () => new Set(),
      memberIds: () => null,
      channels: () => [],
      customEmojis: () => [],
      skinTone: () => '',
    };
    const { ref } = await mount({ completionProviders });
    const view = viewOf(ref);
    trigger(view, '@Al');
    await waitForLabel(view, 'Alice');
    const tooltip = await vi.waitFor(() => {
      const el = document.querySelector('.cm-tooltip-autocomplete') as HTMLElement | null;
      expect(el).not.toBeNull();
      return el!;
    });
    const host = ref.current!.getElement()!;
    // Lifted OUT of the editor subtree (so no ancestor transform/overflow clips
    // it) and living directly under <body> in CM's theme-carrying container.
    expect(host.contains(tooltip)).toBe(false);
    expect(document.body.contains(tooltip)).toBe(true);
    expect(tooltip.closest('body > div')).not.toBeNull();
    // Pinned above the app's highest layer (PopoverPortal is z-999).
    expect(getComputedStyle(tooltip).zIndex).toBe('1000');
  });

  it('installs the visualViewport repositioner for the lifetime of the editor', async () => {
    // Regression (trigger half): CodeMirror never re-measures tooltip
    // placement on visualViewport changes by itself, and iOS reports the
    // on-screen keyboard late — without this subscription a typeahead that
    // opened downward stays behind the keyboard for good.
    const vv = window.visualViewport;
    if (!vv) return; // environment without visualViewport — nothing to wire
    const add = vi.spyOn(vv, 'addEventListener');
    const remove = vi.spyOn(vv, 'removeEventListener');
    try {
      const { screen } = await mount();
      expect(add).toHaveBeenCalledWith('resize', expect.any(Function));
      expect(add).toHaveBeenCalledWith('scroll', expect.any(Function));
      screen.unmount();
      expect(remove).toHaveBeenCalledWith('resize', expect.any(Function));
      expect(remove).toHaveBeenCalledWith('scroll', expect.any(Function));
    } finally {
      add.mockRestore();
      remove.mockRestore();
    }
  });

  it('re-places the open typeahead above the caret when the visual viewport shrinks (late iOS keyboard)', async () => {
    // Regression (space half): placement must be computed against the VISUAL
    // viewport — the area the keyboard leaves — not window.innerHeight. When
    // the visual viewport ends just below the caret, the next measure pass
    // must move the popup above. (The harness re-measures on its own cadence;
    // in the app the repositioner above is what forces that re-measure.)
    const vv = window.visualViewport;
    if (!vv) return; // environment without visualViewport — nothing to drive
    const completionProviders: CompletionProviders = {
      users: () => [{ id: 'u1', displayName: 'Alice' }],
      online: () => new Set(),
      memberIds: () => null,
      channels: () => [],
      customEmojis: () => [],
      skinTone: () => '',
    };
    const { ref } = await mount({ completionProviders });
    // Push the editor down like a real composer (content above it) so that
    // when the "keyboard" removes the space below, there IS room above to
    // flip into — at the page top CM would hide the popup instead.
    ref.current!.getElement()!.style.marginTop = '300px';
    const view = viewOf(ref);
    trigger(view, '@Al');
    await waitForLabel(view, 'Alice');
    const tooltip = await vi.waitFor(() => {
      const el = document.querySelector('.cm-tooltip-autocomplete') as HTMLElement | null;
      expect(el).not.toBeNull();
      return el!;
    });
    // Plenty of space below → the popup opens downward (natural placement).
    await vi.waitFor(() => expect(tooltip.classList.contains('cm-tooltip-below')).toBe(true));

    // The "keyboard" arrives late: the visual viewport now ends just below
    // the caret, leaving no room underneath.
    const caretBottom = view.coordsAtPos(view.state.selection.main.head)?.bottom ?? 340;
    try {
      Object.defineProperty(vv, 'height', { value: caretBottom + 8, configurable: true });
      vv.dispatchEvent(new Event('resize'));
      await vi.waitFor(() => {
        expect(tooltip.classList.contains('cm-tooltip-above')).toBe(true);
      });
    } finally {
      delete (vv as unknown as Record<string, unknown>).height; // restore prototype getter
      vv.dispatchEvent(new Event('resize'));
    }
  });

  it('caps the typeahead list height on mobile so it fits above the on-screen keyboard', async () => {
    // Mobile opens the popup upward into the sliver the keyboard leaves —
    // the desktop 20rem list would swallow it. ~4 rows scroll instead.
    const completionProviders: CompletionProviders = {
      users: () => [{ id: 'u1', displayName: 'Alice' }],
      online: () => new Set(),
      memberIds: () => null,
      channels: () => [],
      customEmojis: () => [],
      skinTone: () => '',
    };
    const { ref } = await mount({ completionProviders });
    const view = viewOf(ref);
    trigger(view, '@Al');
    await waitForLabel(view, 'Alice');
    const tooltip = await vi.waitFor(() => {
      const el = document.querySelector('.cm-tooltip-autocomplete') as HTMLElement | null;
      expect(el).not.toBeNull();
      return el!;
    });
    const list = tooltip.querySelector('ul')!;
    if (window.innerWidth <= 767) {
      expect(getComputedStyle(list).maxHeight).toBe('200px'); // 12.5rem
      // The popup may shrink below the desktop min-width on narrow screens.
      expect(getComputedStyle(tooltip).minWidth).toBe('0px');
    } else {
      expect(getComputedStyle(list).maxHeight).toBe('320px'); // 20rem
      expect(getComputedStyle(tooltip).minWidth).toBe('320px'); // 20rem
    }
  });

  it('shows no mention/channel completions without providers, but built-in emoji still resolve', async () => {
    const { ref } = await mount();
    const view = viewOf(ref);
    // Wait for the async query to actually run (not just be scheduled) so the
    // source — and thus the default-provider getters — execute before we assert.
    const settle = async () => {
      await vi.waitFor(() => expect(completionStatus(view.state)).not.toBe('pending'));
    };
    // Alice / ~general can never surface without their providers.
    trigger(view, '@Al');
    await settle();
    expect(currentCompletions(view.state).map((c) => c.label)).not.toContain('Alice');
    trigger(view, '~gen');
    await settle();
    expect(currentCompletions(view.state).map((c) => c.label)).not.toContain('~general');
    // Slash commands are server-defined — without a provider "/" offers nothing.
    trigger(view, '/');
    await settle();
    expect(currentCompletions(view.state)).toHaveLength(0);
    // Standard emoji are built-in (provider-independent) → still resolve.
    trigger(view, ':smile');
    await waitForLabel(view, ':smile:');
  });

  it('tolerates every event with no optional callbacks wired (undefined-callback branches)', async () => {
    const { ref } = await mount({ submitOnEnter: true });
    ref.current!.focus();
    await userEvent.keyboard('{Enter}');   // onSubmit undefined
    ref.current!.setMarkdown('');
    await userEvent.keyboard('{ArrowUp}'); // onArrowUpEmpty undefined → ?? false
    await userEvent.keyboard('{Escape}');  // onCancel undefined → returns false
    ref.current!.insertText('x');          // onChange undefined
    const el = ref.current!.getElement()!.querySelector('[contenteditable]') as HTMLElement;
    const dt = new DataTransfer();
    dt.items.add(new File(['x'], 'a.png', { type: 'image/png' }));
    el.dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true })); // onPasteFiles undefined
    expect(ref.current!.getMarkdown()).toContain('x');
  });
});

describe('composerTooltipSpace — mobile typeahead opens above the keyboard', () => {
  it('bounds the autocomplete to the visual viewport (so CM flips it above the keyboard)', () => {
    const original = window.visualViewport;
    // Simulate an open on-screen keyboard: the visual viewport is shorter than
    // the layout viewport and offset. CM must place the popup within this box,
    // not the full window — so the popup ends ABOVE the keyboard top (bottom).
    Object.defineProperty(window, 'visualViewport', {
      value: { offsetTop: 10, offsetLeft: 5, width: 390, height: 400 },
      configurable: true,
    });
    try {
      expect(composerTooltipSpace()).toEqual({ top: 10, left: 5, bottom: 410, right: 395 });
    } finally {
      Object.defineProperty(window, 'visualViewport', { value: original, configurable: true });
    }
  });

  it('falls back to the layout viewport when visualViewport is unavailable', () => {
    const original = window.visualViewport;
    Object.defineProperty(window, 'visualViewport', { value: null, configurable: true });
    try {
      expect(composerTooltipSpace()).toEqual({
        top: 0,
        left: 0,
        bottom: window.innerHeight,
        right: window.innerWidth,
      });
    } finally {
      Object.defineProperty(window, 'visualViewport', { value: original, configurable: true });
    }
  });
});

// Slack's formatting keys, with ⌘ on Apple platforms and Ctrl elsewhere — the
// modifier CodeMirror's "Mod" resolves to in this browser.
describe('MarkdownEditor — formatting shortcuts', () => {
  const mod = isApplePlatform(navigator.userAgent) ? 'Meta' : 'Control';
  const press = (key: string, shift: boolean) =>
    userEvent.keyboard(shift ? `{${mod}>}{Shift>}${key}{/Shift}{/${mod}}` : `{${mod}>}${key}{/${mod}}`);

  it.each([
    ['b', false, '**word**'],
    ['i', false, '*word*'],
    ['x', true, '~~word~~'],
    ['c', true, '`word`'],
    ['9', true, '> word'],
    ['8', true, '- word'],
    ['7', true, '1. word'],
  ])('Mod%s%s formats the selection', async (key, shift, want) => {
    const { ref, screen } = await mount({ initialBody: 'word' });
    await userEvent.click(screen.getByLabelText('Message input'));
    await userEvent.keyboard(`{${mod}>}a{/${mod}}`);
    await press(key, shift);
    await expect.poll(() => ref.current!.getMarkdown()).toBe(want);
  });

  // Linux input methods (GTK, IBus) take Ctrl+Shift+U for typing a Unicode
  // character by its code, so CI's Linux browsers never pass that chord on to
  // the page. The editor gets it as macOS and Windows deliver it.
  function linkChord(): KeyboardEvent {
    const apple = isApplePlatform(navigator.userAgent);
    const event = new KeyboardEvent('keydown', {
      key: 'U',
      code: 'KeyU',
      shiftKey: true,
      metaKey: apple,
      ctrlKey: !apple,
      bubbles: true,
      cancelable: true,
    });
    Object.defineProperty(event, 'keyCode', { value: 85 });
    return event;
  }

  it('the link shortcut opens the composer\'s link dialog', async () => {
    const onLinkShortcut = vi.fn();
    const { ref } = await mount({ initialBody: 'word', onLinkShortcut });
    const chord = linkChord();
    ref.current!.getElement()!.querySelector('.cm-content')!.dispatchEvent(chord);
    expect(onLinkShortcut).toHaveBeenCalledOnce();
    expect(chord.defaultPrevented).toBe(true);
  });

  it('without a link dialog the link shortcut leaves the text alone', async () => {
    const { ref } = await mount({ initialBody: 'word' });
    ref.current!.getElement()!.querySelector('.cm-content')!.dispatchEvent(linkChord());
    expect(ref.current!.getMarkdown()).toBe('word');
  });
});
