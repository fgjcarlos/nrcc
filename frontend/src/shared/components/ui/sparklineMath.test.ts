import { describe, expect, it } from 'vitest';
import { levelFor, sparklinePaths } from './sparklineMath';

describe('sparklinePaths', () => {
  it('needs two points', () => {
    expect(sparklinePaths([])).toBeNull();
    expect(sparklinePaths([5])).toBeNull();
  });

  it('spans the full width and scales to the series range', () => {
    const paths = sparklinePaths([0, 10]);
    expect(paths?.line).toBe('M0.00,28.00L100.00,2.00');
    expect(paths?.area).toBe('M0.00,28.00L100.00,2.00L100,30L0,30Z');
  });

  it('draws a flat series on the baseline', () => {
    expect(sparklinePaths([4, 4])?.line).toBe('M0.00,28.00L100.00,28.00');
  });
});

describe('levelFor', () => {
  it('maps a value onto its thresholds', () => {
    expect(levelFor(50, 80, 95)).toBe('ok');
    expect(levelFor(80, 80, 95)).toBe('warn');
    expect(levelFor(97, 80, 95)).toBe('alarm');
    expect(levelFor(undefined, 80, 95)).toBe('ok');
  });
});
