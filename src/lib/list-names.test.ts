import { expect, it } from 'vitest';
import { listNames } from './list-names';

it.each([
  [[], ''],
  [['Bob'], 'Bob'],
  [['Bob', 'Carol'], 'Bob and Carol'],
  [['Bob', 'Carol', 'Dan'], 'Bob, Carol and Dan'],
  [['Bob', 'Carol', 'Dan', 'Erin'], 'Bob, Carol and 2 others'],
])('reads out %j as "%s"', (names, text) => {
  expect(listNames(names)).toBe(text);
});
