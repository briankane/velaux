import type { UIParam } from '@velaux/data';

import { getDomain } from '../utils/common';
import { get, post, put } from './request';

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

// WhatItMade is an object an application has made.
export interface WhatItMade {
  kind: string;
  name: string;
  namespace?: string;
  cluster?: string;
}

// ApplicationTemplate is the template an application is made from, and the form that changes it. Its version is the
// one the form is for.
export interface ApplicationTemplate extends AppTemplate {
  /** installed is the version the application runs. */
  installed: string;
  /** update is the newest release, where the application runs an older version. */
  update?: string;
  /** withdrawn is set where the hub no longer has this version for the project. */
  withdrawn?: boolean;
  uiSchema?: UIParam[];
  parameters: Record<string, unknown>;
  /** dropped are the parameters set now that this version does not take. */
  dropped?: string[];
  generation: number;
  objects: WhatItMade[];
  configNamespace: string;
}

export interface ChangeRequest {
  version: string;
  generation: number;
  revision?: string;
  parameters: Record<string, unknown>;
}

export type Changed = 'added' | 'removed' | 'changed';

export interface ParameterChange {
  name: string;
  label?: string;
  change: Changed;
  was?: unknown;
  is?: unknown;
  hidden?: boolean;
}

export interface ObjectChange extends MadeObject {
  change?: Changed;
}

/** TemplateChange is what a change does, or why the hub refuses it. */
export interface TemplateChange {
  refused?: string;
  unchanged?: boolean;
  from: string;
  to: string;
  parameters: ParameterChange[];
  objects: ObjectChange[];
  unknown?: boolean;
}

const ofApplication = (appName: string) =>
  `${getDomain().APIBASE}/api/v1/applications/${encodeURIComponent(appName)}/app_template`;

export function getApplicationTemplate(
  appName: string,
  at: { version?: string; revision?: string } = {}
): Promise<ApplicationTemplate> {
  return get(ofApplication(appName), { params: at, customError: true });
}

export function previewTemplateChange(appName: string, request: ChangeRequest): Promise<TemplateChange> {
  return post(`${ofApplication(appName)}/preview`, request, true);
}

export function changeApplicationTemplate(appName: string, request: ChangeRequest): Promise<Installed> {
  return put(ofApplication(appName), request, true);
}
