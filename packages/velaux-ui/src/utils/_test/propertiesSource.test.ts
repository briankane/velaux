import { expect } from 'chai';

import { defaultSecretKey, editable, keptByHub, propertiesModes, propertiesRequest } from '../propertiesSource';

describe('where a config takes its properties', () => {
  it('offers a form, code or a Secret for a ConfigTemplate', () => {
    expect(propertiesModes({ legacy: false, sensitive: false })).to.deep.equal(['native', 'code', 'secret']);
  });

  it('offers only a Secret for a sensitive template, whose properties VelaUX may not write', () => {
    expect(propertiesModes({ legacy: false, sensitive: true })).to.deep.equal(['secret']);
  });

  it('offers a sensitive template its form where the hub keeps the values', () => {
    const template = { legacy: false, sensitive: true, keepsValues: true };
    expect(propertiesModes(template)).to.deep.equal(['native', 'code', 'secret']);
    expect(propertiesModes(template, true)).to.deep.equal(['kept', 'native', 'code', 'secret']);
  });

  it('knows the Secret the hub keeps a config in, and leaves it as it is', () => {
    expect(keptByHub('orders', { name: 'orders-properties' })).to.equal(true);
    expect(keptByHub('orders', { name: 'mine' })).to.equal(false);
    expect(keptByHub('orders', undefined)).to.equal(false);
    expect(propertiesRequest('kept', { a: 1 }, { name: 'orders-properties' })).to.deep.equal({
      propertiesFrom: { secretRef: { name: 'orders-properties' } },
    });
  });

  it('opens a sensitive config only where its properties come from a Secret', () => {
    expect(editable({ sensitive: false })).to.equal(true);
    expect(editable({ sensitive: true })).to.equal(false);
    expect(editable({ sensitive: true, propertiesFrom: { secretRef: { name: 'orders-properties' } } })).to.equal(true);
  });

  it('offers no Secret for a legacy template, whose configs are Secrets VelaUX writes', () => {
    expect(propertiesModes({ legacy: true, sensitive: false })).to.deep.equal(['native', 'code']);
    expect(propertiesModes(undefined)).to.deep.equal(['native', 'code']);
  });

  it('picks the properties key when the Secret has one, else its first', () => {
    expect(defaultSecretKey(['config', 'properties'])).to.equal('properties');
    expect(defaultSecretKey(['config', 'token'])).to.equal('config');
    expect(defaultSecretKey([])).to.equal('properties');
  });

  it('sends the properties inline, or names the Secret in their place', () => {
    expect(propertiesRequest('native', { a: 1 })).to.deep.equal({ properties: '{"a":1}' });
    expect(propertiesRequest('code', { a: 1 })).to.deep.equal({ properties: '{"a":1}' });
    expect(propertiesRequest('secret', { a: 1 }, { name: 'hf', key: 'properties' })).to.deep.equal({
      propertiesFrom: { secretRef: { name: 'hf', key: 'properties' } },
    });
  });
});
