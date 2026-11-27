import { describe, expect, it } from 'vitest';
import type { UciOption } from './protocol';
import { advancedOptions, extraOptionsFrom } from './settings';

const opts: UciOption[] = [
  { name: 'Threads', type: 'spin', default: '1', min: 1, max: 512 },
  { name: 'Hash', type: 'spin', default: '16' },
  { name: 'MultiPV', type: 'spin', default: '1' },
  { name: 'UCI_ShowWDL', type: 'check', default: 'false' },
  { name: 'UCI_Chess960', type: 'check', default: 'false' },
  { name: 'Clear Hash', type: 'button', default: '' },
  { name: 'Backend', type: 'combo', default: 'cuda-auto', vars: ['cuda-auto', 'eigen'] },
  { name: 'WeightsFile', type: 'string', default: '' },
];

describe('settings', () => {
  it('hides core options, buttons and Chess960', () => {
    expect(advancedOptions(opts).map((o) => o.name)).toEqual(['Backend', 'WeightsFile']);
  });

  it('saves only non-default values and keeps unknown keys', () => {
    const shown = advancedOptions(opts);
    const values = new Map([
      ['Backend', 'eigen'],
      ['WeightsFile', ''],
    ]);
    expect(extraOptionsFrom(shown, values, { WeightsFile: '/old.pb.gz', Legacy: 'x' })).toEqual({
      Backend: 'eigen',
      Legacy: 'x',
    });
  });
});
