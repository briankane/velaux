import { Button } from '@alifd/next';
import React, { useState } from 'react';

import type { AppTemplate } from '../../api/appTemplate';
import Empty from '../../components/Empty';
import { Translation } from '../../components/Translation';
import type { Failure } from '../../utils/polling';
import { sentence, titleOf } from './library';

// TemplateIcon is a template's own icon, or its initial where it has none that loads.
export const TemplateIcon = (props: { template: Pick<AppTemplate, 'name' | 'title' | 'icon'> }) => {
  const { template } = props;
  const [broken, setBroken] = useState(false);
  return template.icon && !broken ? (
    <img src={template.icon} alt="" onError={() => setBroken(true)} />
  ) : (
    <span>{titleOf(template).charAt(0).toUpperCase()}</span>
  );
};

// Unread is a page whose read failed.
export const Unread = (props: { failure: Failure; onRetry: () => void }) => (
  <Empty
    message={
      <div className="library-unread">
        <span>{sentence(props.failure.message) || <Translation>VelaUX couldn&apos;t be reached.</Translation>}</span>
        <Button onClick={props.onRetry}>
          <Translation>Try Again</Translation>
        </Button>
      </div>
    }
  />
);
