import type { ComponentMigration } from '@velaux/data';

// Migration is a component's change of type in one cluster of an environment.
export type Migration = ComponentMigration & { env: string; cluster: string };

export interface MigratingIn {
  envName: string;
  status?: { services?: Array<{ name: string; cluster?: string; migration?: ComponentMigration }> };
}

// migrationsOf are the changes of type component is part way through, or that failed, by environment and cluster.
export function migrationsOf(component: string, statuses: MigratingIn[]): Migration[] {
  const out: Migration[] = [];
  statuses.forEach(({ envName: env, status }) =>
    (status?.services || []).forEach(({ name, cluster = '', migration }) => {
      const at = cluster || 'local';
      // It may be in several namespaces of a cluster, which one Operation migrates.
      if (name === component && migration && !out.some((m) => m.env === env && m.cluster === at)) {
        out.push({ ...migration, env, cluster: at });
      }
    })
  );
  return out;
}

// migrating is whether KubeVela is changing the type of anything.
export const migrating = (statuses: MigratingIn[]) =>
  statuses.some((s) => s.status?.services?.some((one) => one.migration?.state === 'Migrating'));
