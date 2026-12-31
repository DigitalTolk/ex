import { render } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { ChatWarmUp } from './ChatWarmUp';

it('stops when the list is left first', () => {
  vi.useFakeTimers();
  try {
    const { container, unmount } = render(<ChatWarmUp />);
    expect(vi.getTimerCount()).toBe(1);
    expect(container).toBeEmptyDOMElement();
    unmount();
    expect(vi.getTimerCount()).toBe(0);
  } finally {
    vi.useRealTimers();
  }
});
