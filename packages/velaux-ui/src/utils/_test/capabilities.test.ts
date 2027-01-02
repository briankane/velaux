import { expect } from 'chai';

import { allCapabilities, capabilitiesOf } from '../capabilities';

describe('controller capabilities', () => {
  it('are what system_info reports', () => {
    const caps = {
      velaCoreVersion: '1.10.10',
      reconcileInterval: false,
      workflowRestart: false,
      workflowLoops: false,
      globalSharedWorkflows: false,
      operations: true,
      applicationTriggers: false,
    };
    expect(capabilitiesOf({ capabilities: caps })).to.deep.equal(caps);
  });

  it('assume what a server does not report', () => {
    const caps = { velaCoreVersion: '1.11.2', reconcileInterval: true, workflowRestart: false } as any;
    expect(capabilitiesOf({ capabilities: caps })).to.deep.equal({
      ...caps,
      workflowLoops: true,
      globalSharedWorkflows: true,
      operations: false,
      applicationTriggers: true,
    });
  });

  it('are all assumed from a server that reports none, but for Operations', () => {
    expect(capabilitiesOf({})).to.deep.equal({ ...allCapabilities, operations: false });
    expect(capabilitiesOf(undefined)).to.deep.equal({ ...allCapabilities, operations: false });
  });

  it('leave Operations unknown until it is reported', () => {
    expect(allCapabilities.operations).to.equal(undefined);
  });
});
