export interface CreateEnvRequest {
  name: string;
  alias?: string;
  project: string;
  description?: string;
  targets?: string[];
  namespace?: string;
  // clusters are where the env deploys, with Tenants on.
  clusters?: string[];
}

export interface Env {
  name: string;
  alias?: string;
  description?: string;
  namespace: string;
  targets?: NameAlias[];
  // clusters are where the env deploys, with Tenants on; fixed is set where a hub admin chose that.
  clusters?: string[];
  fixed?: boolean;
  project: NameAlias;
  createTime?: string;
  updateTime?: string;
}

export interface EnvListResponse {
  envs: Env[];
  total: number;
}

export interface NameAlias {
  name: string;
  alias?: string;
}
