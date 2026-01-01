import { expect } from 'chai';

import { placementNote, placementState } from '../placement';

describe('where a component runs', () => {
  const on = (more: object) => ({ component: 'api', topology: 'eu', clusters: ['eu-1'], ...more });
  it('says how many clusters it has where it needs more, before anything else', () => {
    expect(placementState(on({ minClusters: 2, staying: ['eu-1'] }))).to.include({
      tone: 'suspended',
      has: 1,
      needs: 2,
    });
    expect(placementState(on({ minClusters: 1 })).label).to.equal('Placed');
    expect(placementState({ component: 'api', topology: 'eu', minClusters: 1 })).to.include({ has: 0, needs: 1 });
  });
  it('says what holds it, or what it is leaving', () => {
    expect(placementState(on({ staying: ['eu-1'], leaving: ['eu-2'] })).label).to.equal('Kept');
    expect(placementNote(on({ staying: ['eu-1'] }))?.clusters).to.equal('eu-1');
    expect(placementState(on({ leaving: ['eu-2', 'eu-3'] })).label).to.equal('Moving');
    expect(placementNote(on({ leaving: ['eu-2', 'eu-3'] }))?.clusters).to.equal('eu-2, eu-3');
  });
  it('is nowhere where no cluster suits it', () => {
    expect(placementState({ component: 'api', topology: 'eu' }).label).to.equal('No Clusters');
    expect(placementNote({ component: 'api', topology: 'eu' })).to.equal(undefined);
  });
});
