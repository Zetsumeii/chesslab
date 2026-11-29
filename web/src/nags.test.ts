import { describe, expect, it } from 'vitest';
import { annotation, formatNags, nagGlyph, toggleNag } from './nags';

describe('nagGlyph', () => {
  it('knows picker and other symbols, falls back to $n', () => {
    expect(nagGlyph(1)).toBe('!');
    expect(nagGlyph(14)).toBe('⩲');
    expect(nagGlyph(146)).toBe('N');
    expect(nagGlyph(44)).toBe('=∞');
    expect(nagGlyph(200)).toBe('$200');
  });
});

describe('formatNags', () => {
  it('attaches move symbols and spaces the others', () => {
    expect(formatNags([])).toBe('');
    expect(formatNags([6])).toBe('?!');
    expect(formatNags([14])).toBe(' ⩲');
    expect(formatNags([14, 6])).toBe('?! ⩲');
    expect(formatNags([1, 14, 146, 200])).toBe('! ⩲ N $200');
  });
});

describe('toggleNag', () => {
  it('replaces within an exclusive group and clears when set', () => {
    expect(toggleNag([1], 6)).toEqual([6]);
    expect(toggleNag([6], 6)).toEqual([]);
    expect(toggleNag([1, 14], 16)).toEqual([1, 16]);
  });

  it('accumulates extras and keeps group order', () => {
    expect(toggleNag([146], 36)).toEqual([146, 36]);
    expect(toggleNag([146, 36], 146)).toEqual([36]);
    expect(toggleNag([14, 146], 5)).toEqual([5, 14, 146]);
  });

  it('keeps unknown NAGs at the end', () => {
    expect(toggleNag([200, 14], 1)).toEqual([1, 14, 200]);
  });
});

describe('annotation', () => {
  it('formats symbols and comment', () => {
    expect(annotation({ san: 'Bc5', nags: [6, 14], comment: 'punish with c3' })).toBe('Bc5?! ⩲ — punish with c3');
    expect(annotation({ san: 'e4', nags: [1], comment: '' })).toBe('e4!');
    expect(annotation({ san: 'e4', nags: [], comment: ' central ' })).toBe('e4 — central');
    expect(annotation({ san: 'e4', nags: [], comment: '  ' })).toBe('');
  });
});
