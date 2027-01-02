import type { ControllerCapabilities } from '@velaux/data';

// allCapabilities is what a controller is assumed to have until it is known,
// and when it cannot be read: all but Operations, which it has to report.
export const allCapabilities: ControllerCapabilities = {
  reconcileInterval: true,
  workflowRestart: true,
  workflowLoops: true,
  globalSharedWorkflows: true,
  applicationTriggers: true,
};

// capabilitiesOf is the capabilities a system_info response reports, with any
// it does not report assumed.
export function capabilitiesOf(info?: { capabilities?: Partial<ControllerCapabilities> }): ControllerCapabilities {
  return { ...allCapabilities, operations: false, ...info?.capabilities };
}
