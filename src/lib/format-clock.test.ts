import { expect, it } from 'vitest';
import { formatClock } from './format';

it.each([
  [0, '0:00'],
  [7.9, '0:07'],
  [750, '12:30'],
  [3723, '1:02:03'],
])('formatClock(%d) is %s', (seconds, shown) => {
  expect(formatClock(seconds)).toBe(shown);
});
