import * as yaml from 'js-yaml';
import * as React from 'react';
import { v4 as uuid } from 'uuid';

import { detailResource } from '../../../../api/observation';
import DefinitionCode from '../../../../components/DefinitionCode';
import DrawerWithFooter from '../../../../components/Drawer';
import Empty from '../../../../components/Empty';
import { If } from '../../../../components/If';
import type { ResourceTreeNode, ResourceObject } from '@velaux/data';

type ResourceProps = {
  resource: ResourceTreeNode;
  // project is the application's, which the resource is read as.
  project: string;
  // load reads the resource in place of the application's way.
  load?: (resource: ResourceTreeNode) => Promise<{ resource: ResourceObject }>;
  onClose: () => void;
};

function loadResource(resource: ResourceTreeNode, project: string, setResource: any, load?: ResourceProps['load']) {
  if (load) {
    load(resource).then(
      (res) => setResource(res.resource),
      () => setResource(null)
    );
    return;
  }
  if (resource.name && resource.kind && resource.apiVersion) {
    detailResource({
      project,
      name: resource.name,
      namespace: resource.namespace,
      kind: resource.kind,
      apiVersion: resource.apiVersion,
      cluster: resource.cluster || 'local',
    }).then((res?: { resource: ResourceObject }) => {
      if (res && res.resource) {
        delete res.resource.metadata.managedFields;
        setResource(res.resource);
      } else {
        setResource(null);
      }
    });
  }
}

export function nodeKey(resource: ResourceTreeNode, sep = '-') {
  return [resource.cluster || '', resource.kind || '', resource.namespace, resource.name].join(sep);
}

export const ShowResource = (props: ResourceProps) => {
  // null once it was asked for and could not be read.
  const [resource, setResource] = React.useState<ResourceObject | null>();

  const { load, project } = props;
  React.useEffect(() => {
    setResource(undefined);
    loadResource(props.resource, project, setResource, load);
  }, [props.resource, project, load]);
  const containerId = uuid();
  return (
    <React.Fragment>
      <DrawerWithFooter title={nodeKey(props.resource, '/')} placement="right" width={600} onClose={props.onClose}>
        <If condition={resource}>
          <div id={containerId} style={{ height: 'calc(100vh - 100px)' }}>
            <DefinitionCode
              id={containerId + 'content'}
              containerId={containerId}
              language={'yaml'}
              readOnly={true}
              value={yaml.dump(resource)}
            />
          </div>
        </If>
        <If condition={!resource}>
          <Empty message={resource === null ? 'The resource could not be read' : 'Loading the resource'} />
        </If>
      </DrawerWithFooter>
    </React.Fragment>
  );
};
