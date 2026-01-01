import { Message } from '@alifd/next';
import type { TargetCluster } from '@velaux/data';

import { applyProjectConfigDistribution, getProjectConfigDistributions } from '../../api/config';
import i18n from '../../i18n';
import type { Binding } from '../../utils/configDistribution';
import {
  distributionName,
  distributionRefusal,
  distributionTargets,
  reachesAll,
  targetNamespaces,
} from '../../utils/configDistribution';

// sendConfig sends a project's Config to where an application runs, so its
// Secret is there for it.
export async function sendConfig(
  runsIn: Promise<Binding[]>,
  config: { name: string; project: string; namespace: string }
) {
  const { name, project, namespace } = config;
  let targets: TargetCluster[] = [];
  try {
    const [bindings, dists]: [Binding[], any] = await Promise.all([
      runsIn,
      getProjectConfigDistributions({ projectName: project, customError: true }),
    ]);
    const existing = (dists?.distributions || []).find((d: any) => d.name === distributionName(name));
    targets = distributionTargets(bindings, existing, namespace);
    if (targets.length === 0 || reachesAll(targets, existing)) {
      return;
    }
    await applyProjectConfigDistribution(
      project,
      { name: distributionName(name), targets, configs: [{ name, namespace }] },
      true
    );
    Message.success(i18n.t('The config is sent to the application targets').toString());
  } catch (err) {
    const namespaces = targetNamespaces(targets);
    if (distributionRefusal(err) === 'restricted') {
      Message.warning({
        content: i18n
          .t(
            "This cluster restricts ref-objects, so VelaUX can't copy the Config to {{namespaces}}. Ask a platform admin, or create the Config in {{namespaces}}.",
            { namespaces }
          )
          .toString(),
        duration: 10000,
      });
      return;
    }
    Message.warning(
      i18n
        .t('The config could not be sent to the application targets; distribute it from the project Configs')
        .toString()
    );
  }
}
