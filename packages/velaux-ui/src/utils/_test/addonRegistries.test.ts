import { expect } from 'chai';

import { experimentalRegistry } from '../../pages/Addons/components/registry-manage/registries';

describe('addon registries', () => {
  it('adds the experimental catalog from where KubeVela publishes it', () => {
    expect(experimentalRegistry).to.deep.equal({
      name: 'experimental',
      helm: { url: 'https://kubevela.github.io/catalog/experimental' },
    });
  });
});
