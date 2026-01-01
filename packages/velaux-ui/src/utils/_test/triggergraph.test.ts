import { expect } from 'chai';

import { triggerGroup } from '../../pages/ApplicationStatus/components/ApplicationGraph/triggers';

describe('triggerGroup', () => {
  it('draws every trigger the environment runs as one node, linked once to the Application', () => {
    const spec = { name: 'rotate', source: { type: 'cronjob' }, action: { type: 'restart-workflow' } };
    const group = triggerGroup([{ name: 'rotate', lastResult: 'Succeeded' }, { name: 'gone' }], [spec], 'app-key');
    expect(group?.nodeType).to.equal('triggers');
    expect(group?.links).to.deep.equal(['app-key']);
    expect(group?.triggerRows?.map((r) => r.status.name)).to.deep.equal(['rotate', 'gone']);
    expect(group?.triggerRows?.[0].spec).to.equal(spec);
    expect(group?.triggerRows?.[1].spec).to.equal(undefined);
  });
  it('draws nothing when status has no triggers', () => {
    expect(triggerGroup(undefined, [], 'app-key')).to.equal(undefined);
    expect(triggerGroup([], [], 'app-key')).to.equal(undefined);
  });
});
