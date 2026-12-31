import 'mocha';
import { assert } from 'chai';

import { shortDuration } from '../shortDuration';

describe('shortDuration', () => {
  it('drops the zero parts a Go duration ends with', () => {
    assert.equal(shortDuration('15m0s'), '15m');
    assert.equal(shortDuration('24h0m0s'), '24h');
    assert.equal(shortDuration('1h30m0s'), '1h30m');
    assert.equal(shortDuration('45s'), '45s');
    assert.equal(shortDuration('30m'), '30m');
    assert.equal(shortDuration(undefined), '');
  });
});
