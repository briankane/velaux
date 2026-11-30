import { expect } from 'chai';

import { definitionObject, typeKey, typeShortName } from '../definitionType';

describe('definitionType', () => {
  it('names the object a type resolves to', () => {
    expect(definitionObject('webservice')).to.equal('webservice');
    expect(definitionObject('webservice@v2')).to.equal('webservice');
    expect(definitionObject('kserve/v1alpha1/inference-service')).to.equal('kserve-v1alpha1-inference-service');
    expect(definitionObject('kserve/v1alpha1/inference-service@v3')).to.equal('kserve-v1alpha1-inference-service');
    expect(definitionObject('v1/bucket')).to.equal('v1/bucket');
    expect(definitionObject(undefined)).to.equal('');
  });
  it('keys a type with no slash, keeping its pin', () => {
    expect(typeKey('webservice@v2')).to.equal('webservice@v2');
    expect(typeKey('kserve/v1alpha1/inference-service')).to.equal('kserve-v1alpha1-inference-service');
    expect(typeKey('kserve/v1alpha1/inference-service@v3')).to.equal('kserve-v1alpha1-inference-service@v3');
  });
  it('gives the short name a default name is made from', () => {
    expect(typeShortName('kserve/v1alpha1/inference-service@v3')).to.equal('inference-service');
    expect(typeShortName('webservice@v2')).to.equal('webservice');
    expect(typeShortName('webservice')).to.equal('webservice');
  });
});
