import type { ComponentMigration } from '@velaux/data';

// Migration is the change of type of a component, or of the part of it at the path that part is, in one cluster of an
// environment.
export type Migration = ComponentMigration & { env: string; cluster: string; part?: string };

export interface MigratingIn {
  envName: string;
  status?: { services?: Array<{ name: string; cluster?: string; migration?: ComponentMigration }> };
}

// migrationsOf are the changes of type that component and its parts are part way through, or that failed, by environment and
// cluster.
export function migrationsOf(component: string, statuses: MigratingIn[]): Migration[] {
  const out: Migration[] = [];
  statuses.forEach(({ envName: env, status }) =>
    (status?.services || []).forEach(({ name, cluster = '', migration }) => {
      const at = cluster || 'local';
      // It may be in several namespaces of a cluster, which one Operation migrates.
      const part = name.startsWith(`${component}/`) ? name : undefined;
      const seen = out.some((m) => m.env === env && m.cluster === at && m.part === part);
      if ((part || name === component) && migration && !seen) {
        out.push({ ...migration, env, cluster: at, ...(part && { part }) });
      }
    })
  );
  return out;
}

// migrating is whether KubeVela is changing the type of anything.
export const migrating = (statuses: MigratingIn[]) =>
  statuses.some((s) => s.status?.services?.some((one) => one.migration?.state === 'Migrating'));
