import type { UIParam } from '@velaux/data';

import { getDomain } from '../utils/common';
import { get, post } from './request';

/** AppTemplate is an Application template a project may install. */
export interface AppTemplate {
  name: string;
  title?: string;
  description?: string;
  category?: string;
  tags?: string[];
  icon?: string;
  version: string;
  /** versions are newest first. */
  versions: string[];
}

/** Destination is a namespace of a cluster the project may deploy to. */
export interface Destination {
  name: string;
  cluster: string;
  alias?: string;
  namespace: string;
}

/** Place is an env an Application can be installed in, or with no env the project itself. */
export interface Place {
  env?: string;
  alias?: string;
  destinations?: Destination[];
}

export interface AppTemplateDetail extends AppTemplate {
  readme?: string;
  uiSchema?: UIParam[];
  places: Place[];
}

// Installed is the Application an install made: where it goes, and where the project's Configs are.
export interface Installed {
  name: string;
  namespace: string;
  runsIn: Array<{ clusterName: string; namespace: string }>;
  configNamespace: string;
}

export interface InstallRequest {
  name: string;
  version?: string;
  env?: string;
  destinations?: string[];
  parameters?: Record<string, unknown>;
}

export interface MadeObject {
  kind: string;
  name: string;
  component?: string;
}

/** Preview is what an install would make, or why the hub refuses it. */
export interface Preview {
  refused?: string;
  objects?: MadeObject[];
  unknown?: boolean;
}

const templates = (project: string) => `${getDomain().APIBASE}/api/v1/projects/${encodeURIComponent(project)}/app_templates`;
const template = (project: string, name: string) => `${templates(project)}/${encodeURIComponent(name)}`;

export function listAppTemplates(project: string): Promise<{ templates: AppTemplate[] }> {
  return get(templates(project), { customError: true });
}

export function getAppTemplate(project: string, name: string, version?: string): Promise<AppTemplateDetail> {
  return get(template(project, name), { params: { version }, customError: true });
}

export function previewAppTemplate(project: string, name: string, request: InstallRequest): Promise<Preview> {
  return post(`${template(project, name)}/preview`, request, true);
}

export function installAppTemplate(
  project: string,
  name: string,
  request: InstallRequest
): Promise<Installed> {
  return post(`${template(project, name)}/install`, request, true);
}
