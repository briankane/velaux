import type { AddonRegistry } from '@velaux/data';

// experimentalRegistry is KubeVela's experimental addon catalog, a Helm
// repository published beside the official one.
export const experimentalRegistry: Pick<AddonRegistry, 'name' | 'helm'> = {
  name: 'experimental',
  helm: { url: 'https://kubevela.github.io/catalog/experimental' },
};
