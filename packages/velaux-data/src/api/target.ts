import type { NameAlias } from './env';
export type Target = {
  id?: string;
  name: string;
  alias?: string;
  description?: string;
  clusterAlias?: string;
  cluster?: {
    clusterName?: string;
    namespace?: string;
  };
  variable?: any;
  project?: NameAlias;
  // environment is the env the target is of, with Tenants on; fixed is set for one that comes from it or the Tenant.
  environment?: string;
  clusters?: string[];
  fixed?: boolean;
};
export interface ProvideList {
  name: string;
  region: string;
  provider: string;
  createTime: string;
}
