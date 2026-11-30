import { Button } from '@alifd/next';
import React from 'react';

import { hubBase } from '../../utils/hubBase';
import type { PageRefusal } from '../../utils/pageRefusal';
import Empty from '../Empty';
import { Translation } from '../Translation';

// Refused stands in for a page refused as a whole: the hub's own message, or
// the page the user may not read, with the way back to the Global Portal's
// hubs where the hub was opened through one.
export const Refused = (props: { refusal: PageRefusal }) => {
  const { refusal } = props;
  return (
    <Empty
      message={
        <div className="refused">
          <div>
            {refusal.kind === 'hub' ? (
              refusal.message
            ) : (
              <span>
                <Translation>You may not open this page here:</Translation> <Translation>{refusal.label}</Translation>
              </span>
            )}
          </div>
          {hubBase() !== '' && (
            <Button type="primary" style={{ marginTop: 16 }} onClick={() => window.location.assign('/')}>
              <Translation>Pick another hub</Translation>
            </Button>
          )}
        </div>
      }
    />
  );
};
