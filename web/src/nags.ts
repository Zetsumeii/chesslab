/**
 * PGN symbols (NAGs: Numeric Annotation Glyphs), e.g. $1 = "!", $14 = "⩲".
 * The picker offers three groups like Lichess; other NAGs found in
 * imported PGNs are kept and displayed.
 */

export interface NagItem {
  nag: number;
  glyph: string;
  title: string;
}

export interface NagGroup {
  name: 'move' | 'position' | 'extra';
  /** At most one symbol of the group on a move. */
  exclusive: boolean;
  items: readonly NagItem[];
}

export const NAG_GROUPS: readonly NagGroup[] = [
  {
    name: 'move',
    exclusive: true,
    items: [
      { nag: 1, glyph: '!', title: 'Good move' },
      { nag: 2, glyph: '?', title: 'Mistake' },
      { nag: 3, glyph: '!!', title: 'Brilliant move' },
      { nag: 4, glyph: '??', title: 'Blunder' },
      { nag: 5, glyph: '!?', title: 'Interesting move' },
      { nag: 6, glyph: '?!', title: 'Dubious move' },
      { nag: 7, glyph: '□', title: 'Only move' },
    ],
  },
  {
    name: 'position',
    exclusive: true,
    items: [
      { nag: 10, glyph: '=', title: 'Equal position' },
      { nag: 13, glyph: '∞', title: 'Unclear position' },
      { nag: 14, glyph: '⩲', title: 'White is slightly better' },
      { nag: 15, glyph: '⩱', title: 'Black is slightly better' },
      { nag: 16, glyph: '±', title: 'White is better' },
      { nag: 17, glyph: '∓', title: 'Black is better' },
      { nag: 18, glyph: '+−', title: 'White is winning' },
      { nag: 19, glyph: '−+', title: 'Black is winning' },
    ],
  },
  {
    name: 'extra',
    exclusive: false,
    items: [
      { nag: 146, glyph: 'N', title: 'Novelty' },
      { nag: 36, glyph: '↑', title: 'Initiative' },
      { nag: 40, glyph: '→', title: 'Attack' },
      { nag: 132, glyph: '⇆', title: 'Counterplay' },
      { nag: 22, glyph: '⨀', title: 'Zugzwang' },
    ],
  },
];

/** Glyphs of NAGs the picker doesn't offer (display only). */
const OTHER_GLYPHS: Record<number, string> = {
  11: '=',
  12: '=',
  20: '+−',
  21: '−+',
  23: '⨀',
  32: '⟳',
  33: '⟳',
  37: '↑',
  41: '→',
  44: '=∞',
  45: '=∞',
  133: '⇆',
  138: '⊕',
  139: '⊕',
  140: '∆',
};

const ITEMS = new Map<number, { item: NagItem; group: number; index: number }>();
NAG_GROUPS.forEach((g, group) => g.items.forEach((item, index) => ITEMS.set(item.nag, { item, group, index })));

/** The glyph of a NAG, or "$n" when unknown. */
export function nagGlyph(nag: number): string {
  return ITEMS.get(nag)?.item.glyph ?? OTHER_GLYPHS[nag] ?? `$${nag}`;
}

const isMoveNag = (nag: number) => ITEMS.get(nag)?.group === 0;

/**
 * Text to append right after a move's SAN: move symbols attached
 * ("Bc5?!"), the others after a space ("Bc5?! ⩲"). Empty without NAGs.
 */
export function formatNags(nags: readonly number[]): string {
  const move = nags.filter(isMoveNag).map(nagGlyph).join('');
  const rest = nags.filter((n) => !isMoveNag(n)).map(nagGlyph);
  return move + rest.map((g) => ` ${g}`).join('');
}

/**
 * Toggles a NAG: in an exclusive group it replaces the group's other
 * symbol (or clears itself if set); extras are toggled independently.
 * The result is ordered by group, then table order; unknown NAGs are kept
 * at the end.
 */
export function toggleNag(nags: readonly number[], nag: number): number[] {
  const target = ITEMS.get(nag);
  let out: number[];
  if (nags.includes(nag)) out = nags.filter((n) => n !== nag);
  else if (target && NAG_GROUPS[target.group]!.exclusive) out = [...nags.filter((n) => ITEMS.get(n)?.group !== target.group), nag];
  else out = [...nags, nag];
  const rank = (n: number) => {
    const it = ITEMS.get(n);
    return it ? it.group * 1000 + it.index : 1e6;
  };
  return out.map((n, i) => ({ n, i })).sort((a, b) => rank(a.n) - rank(b.n) || a.i - b.i).map((x) => x.n);
}

/** "Bc5?! ⩲ — comment", or "" when the move has neither symbols nor comment. */
export function annotation(m: { san: string; nags: readonly number[]; comment: string }): string {
  const comment = m.comment.trim();
  if (m.nags.length === 0 && !comment) return '';
  return `${m.san}${formatNags(m.nags)}${comment ? ` — ${comment}` : ''}`;
}
