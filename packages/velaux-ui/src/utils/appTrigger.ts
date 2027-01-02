import type { ApplicationTrigger } from '@velaux/data';

// sourceTypes are the sources KubeVela runs a trigger on.
export const sourceTypes = ['resource-watcher', 'cronjob', 'app-event', 'helm-repository', 'oci', 'git'];

// actionTypes are what a trigger can do: to the Application's workflow, to
// one of its components, or to whether the controller reconciles it.
export const actionTypes = [
  'restart-workflow',
  'update-revision',
  'suspend',
  'resume',
  'terminate',
  'restart-step',
  'restart-component',
  'rollback',
  'pause-reconciliation',
  'resume-reconciliation',
];

// stepActions are the actions that name a step; restart-step needs one.
export const stepActions = ['suspend', 'resume', 'restart-step'];

// appEvents are what happens to an Application that an app-event source may fire on.
export const appEvents = [
  'deployed',
  'unhealthy',
  'healthy',
  'workflow-failed',
  'workflow-suspended',
  'workflow-terminated',
  'deleted',
];

// sourceFields are the properties the form edits for each source type, as
// the trigger spells them; any other property is kept as it is.
const sourceFields: Record<string, string[]> = {
  'resource-watcher': ['apiVersion', 'kind', 'name', 'events'],
  cronjob: ['schedule', 'timeZone'],
  'app-event': ['name', 'events', 'step'],
  'helm-repository': ['registry', 'chart', 'version', 'interval'],
  oci: ['registry', 'repository', 'tag', 'version', 'interval'],
  git: ['registry', 'ref', 'version', 'interval'],
};

// TriggerForm is a trigger as the dialog's fields hold it, one field per
// property, prefixed with its source type so switching types loses nothing.
export type TriggerForm = Record<string, any>;

const key = (type: string, field: string) => `${type}.${field}`;

// toForm spreads a trigger over the dialog's fields.
export function toForm(t?: ApplicationTrigger): TriggerForm {
  if (!t) {
    return { sourceType: 'resource-watcher', actionType: 'restart-workflow' };
  }
  const form: TriggerForm = {
    name: t.name,
    sourceType: t.source.type,
    filter: t.filter,
    actionType: t.action.type,
    step: t.action.properties?.step,
    version: t.action.properties?.version,
    component: t.action.properties?.component,
    debounce: t.debounce,
    cooldown: t.cooldown,
    concurrency: t.concurrency,
    suspend: !!t.suspend,
  };
  (sourceFields[t.source.type] || []).forEach((f) => {
    form[key(t.source.type, f)] = t.source.properties?.[f];
  });
  return form;
}

const blank = (v: any) => v === undefined || v === null || v === '' || (Array.isArray(v) && v.length === 0);

// fromForm builds the trigger the dialog's fields describe. Properties of the
// original trigger the form does not edit, such as matchingLabels, are kept
// while its source type stays the same.
export function fromForm(form: TriggerForm, original?: ApplicationTrigger): ApplicationTrigger {
  const type: string = form.sourceType;
  const properties: Record<string, any> =
    original && original.source.type === type ? { ...(original.source.properties || {}) } : {};
  (sourceFields[type] || []).forEach((f) => {
    const v = form[key(type, f)];
    if (blank(v)) {
      delete properties[f];
    } else {
      properties[f] = v;
    }
  });
  const action: ApplicationTrigger['action'] = { type: form.actionType };
  // Properties of the original action the form does not edit are kept while its type stays the same.
  const set: Record<string, any> =
    original && original.action.type === form.actionType ? { ...(original.action.properties || {}) } : {};
  delete set.step;
  delete set.version;
  delete set.component;
  if (stepActions.includes(form.actionType) && !blank(form.step)) {
    set.step = form.step;
  }
  if (form.actionType === 'update-revision' && !blank(form.version)) {
    set.version = form.version;
  }
  if (form.actionType === 'restart-component' && !blank(form.component)) {
    set.component = form.component;
  }
  if (Object.keys(set).length > 0) {
    action.properties = set;
  }
  const t: ApplicationTrigger = { name: form.name, source: { type }, action };
  if (Object.keys(properties).length > 0) {
    t.source.properties = properties;
  }
  ['filter', 'debounce', 'cooldown', 'concurrency'].forEach((f) => {
    if (!blank(form[f])) {
      (t as any)[f] = form[f];
    }
  });
  if (form.suspend) {
    t.suspend = true;
  }
  return t;
}

// sourceSummary is what fires a trigger, in a few words.
export function sourceSummary(t: ApplicationTrigger): string {
  const p = t.source.properties || {};
  switch (t.source.type) {
    case 'resource-watcher': {
      const what = `${p.kind || '?'}${p.name ? ' ' + p.name : ''}`;
      return p.events?.length ? `${what} (${p.events.join(', ')})` : what;
    }
    case 'cronjob':
      return p.timeZone ? `${p.schedule} ${p.timeZone}` : p.schedule || '';
    case 'app-event':
      return `${p.name ? p.name + ' ' : ''}${(p.events || []).join(', ')}`;
    case 'helm-repository':
      return `${p.registry || '?'}/${p.chart || '?'}${p.version ? ' ' + p.version : ''}`;
    case 'oci':
      return `${p.registry || '?'}/${p.repository || '?'}${p.tag ? ':' + p.tag : p.version ? ' ' + p.version : ''}`;
    case 'git':
      return `${p.registry || '?'}${p.ref ? ' ' + p.ref : p.version ? ' ' + p.version : ''}`;
    default:
      return '';
  }
}

// actionSummary is what a trigger does, in a few words.
export function actionSummary(t: ApplicationTrigger): string {
  const { step, version, component } = t.action.properties || {};
  if (step || component) {
    return `${t.action.type} ${step || component}`;
  }
  if (version) {
    return `${t.action.type} to ${version}`;
  }
  return t.action.type;
}
