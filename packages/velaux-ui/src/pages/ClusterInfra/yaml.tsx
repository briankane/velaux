import { Message } from '@alifd/next';
import React from 'react';
import CopyToClipboard from 'react-copy-to-clipboard';
import { AiOutlineCopy } from 'react-icons/ai';

import { getYaml } from '../../api/clusterInfra';
import type { Placed } from '../../api/clusterInfra';
import DefinitionCode from '../../components/DefinitionCode';
import { RowAction } from '../../components/RowAction';
import { Translation } from '../../components/Translation';
import { Loaded, t } from './shared';
import '../ApplicationYaml/index.less';

// YamlOf is an object as the hub has it, read once so that the text stays where it was scrolled to.
export const YamlOf = ({ at }: { at: Placed }) => {
  const id = `ci-yaml-${at.of}-${at.name}`;
  return (
    <Loaded of={id} load={() => getYaml(at)} going={() => false}>
      {({ yaml, hidden }) => (
        <div className="application-yaml">
          <div className="app-tab-toolbar application-yaml-toolbar">
            <span className="app-tab-hint">{hidden && <Translation>Settings are hidden</Translation>}</span>
            <CopyToClipboard text={yaml} onCopy={() => Message.success(t('Copied'))}>
              <RowAction icon={<AiOutlineCopy />} label="Copy" />
            </CopyToClipboard>
          </div>
          <div id={id} className="application-yaml-code" />
          <DefinitionCode containerId={id} language="yaml" readOnly value={yaml} />
        </div>
      )}
    </Loaded>
  );
};
