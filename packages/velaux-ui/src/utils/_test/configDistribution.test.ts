import { expect } from 'chai';

import { distributionName, distributionTargets, reachesAll } from '../configDistribution';

const binding = (...targets: Array<[string, string?]>) => ({
  targets: targets.map(([clusterName, namespace]) => ({ cluster: { clusterName, namespace } })),
});

describe('config distribution for a picked Config', () => {
  it('shares its name with the Configs page', () => {
    expect(distributionName('hf-token')).to.equal('distribute-hf-token');
  });

  it("sends the Config to each of the application's targets once", () => {
    const got = distributionTargets([
      binding(['local', 'shop-dev'], ['eu', 'shop-prod']),
      binding(['local', 'shop-dev']),
    ]);
    expect(got).to.deep.equal([
      { clusterName: 'local', namespace: 'shop-dev' },
      { clusterName: 'eu', namespace: 'shop-prod' },
    ]);
  });

  it('keeps the targets the distribution already reaches', () => {
    const existing = { name: 'distribute-hf-token', targets: [{ clusterName: 'us', namespace: 'other-app' }] };
    const got = distributionTargets([binding(['local', 'shop-dev'])], existing);
    expect(got).to.deep.equal([
      { clusterName: 'us', namespace: 'other-app' },
      { clusterName: 'local', namespace: 'shop-dev' },
    ]);
    expect(reachesAll(got, existing)).to.equal(false);
  });

  it('needs no new distribution when every target is already reached', () => {
    const existing = { name: 'distribute-hf-token', targets: [{ clusterName: 'local', namespace: 'shop-dev' }] };
    const got = distributionTargets([binding(['local', 'shop-dev'])], existing);
    expect(reachesAll(got, existing)).to.equal(true);
    expect(reachesAll(got, undefined)).to.equal(false);
  });

  it('skips a target with no namespace and an application with none', () => {
    expect(distributionTargets([binding(['local']), { targets: undefined }])).to.deep.equal([]);
  });
});
