import { expect } from 'chai';

import {
  changeOf,
  madeIn,
  objectsChanged,
  saveLabel,
  settingsAt,
  settingsLink,
  specLocked,
  touched,
  valueText,
  versionOptions,
  wholeOf,
} from '../settings';

const template: any = wholeOf({
  name: 'postgres',
  title: 'PostgreSQL',
  version: '2.0.0',
  installed: '2.0.0',
  versions: ['2.0.1', '2.0.0', '1.5.0'],
  uiSchema: [
    { jsonKey: 'size', label: 'Size', uiType: 'Select', validate: { defaultValue: 'small' } },
    { jsonKey: 'login', label: 'Login', uiType: 'Input', validate: { required: true } },
  ],
  parameters: { login: 'orders' },
  generation: 3,
  objects: null,
} as any);

describe('the settings of an application from a template', () => {
  it('links to a version or a revision, and reads them back', () => {
    expect(settingsLink('db')).to.equal('/applications/db/template');
    const link = settingsLink('db', { version: '2.0.1', revision: 'db-v1' });
    expect(settingsAt(link.slice(link.indexOf('?')))).to.deep.equal({ version: '2.0.1', revision: 'db-v1' });
    expect(settingsAt('')).to.deep.equal({ version: undefined, revision: undefined });
  });

  it('leaves a default nobody chose to the template', () => {
    const request = changeOf(template, { login: 'orders', size: 'small', note: '' });
    expect(request.parameters).to.deep.equal({ login: 'orders' });
    expect(touched(template, request)).to.equal(false);
    expect(changeOf(template, { login: 'orders', size: 'large' }).parameters).to.deep.equal({
      login: 'orders',
      size: 'large',
    });
    const chosen = { ...template, parameters: { login: 'orders', size: 'small' } };
    expect(changeOf(chosen, { login: 'orders', size: 'small' }).parameters).to.have.property('size');
  });

  it('knows when there is something to ask the hub', () => {
    const none = changeOf(template, template.parameters);
    expect(touched({ ...template, version: '2.0.1' }, none)).to.equal(true);
    expect(touched({ ...template, dropped: ['colour'] }, none)).to.equal(true);
    expect(touched(template, { ...none, revision: 'db-v1' })).to.equal(true);
    expect(touched(template, changeOf(template, {}))).to.equal(true);
  });

  it('says what saving does', () => {
    expect(saveLabel(template)).to.equal('Save');
    expect(saveLabel({ ...template, version: '2.0.1' })).to.equal('Upgrade');
    expect(saveLabel({ ...template, version: '1.5.0' })).to.equal('Change Version');
    expect(saveLabel({ ...template, installed: '1.0.0', version: '2.0.1', update: '2.0.1' })).to.equal('Upgrade');
  });

  it('offers the version it runs even when it is no longer available', () => {
    expect(versionOptions({ ...template, installed: '1.0.0' }, 'Installed').map((o) => o.label)).to.deep.equal([
      '2.0.1',
      '2.0.0',
      '1.5.0',
      '1.0.0 (Installed)',
    ]);
  });

  it('shows changes and what was made', () => {
    expect(['a', 3, false, ['x'], undefined].map(valueText)).to.deep.equal(['a', '3', 'false', '["x"]', '']);
    const objects: any = [{ kind: 'Service', name: 'a' }, { kind: 'Deployment', name: 'a', change: 'changed' }];
    expect(objectsChanged({ objects })).to.deep.equal({ changed: [objects[1]], same: 1 });
    const made = [
      { kind: 'Service', name: 'a', cluster: 'local', namespace: 'x' },
      { kind: 'Service', name: 'a', cluster: 'eu', namespace: 'x' },
      { kind: 'Secret', name: 'a', cluster: 'local', namespace: 'x' },
    ];
    expect(madeIn(made).map((g) => [g.place, g.objects.length])).to.deep.equal([
      ['local / x', 2],
      ['eu / x', 1],
    ]);
  });

  it('locks what its addon or template decides', () => {
    expect(specLocked(undefined)).to.equal(false);
    expect(specLocked({ readOnly: true })).to.equal(true);
    expect(specLocked({ template: { name: 'postgres', version: '1.0.0' } })).to.equal(true);
    expect(specLocked({})).to.equal(false);
  });
});
