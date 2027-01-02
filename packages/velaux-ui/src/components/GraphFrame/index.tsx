import React, { useState } from 'react';
import { AiOutlineMinus } from 'react-icons/ai';
import { IoMdAdd } from 'react-icons/io';

import i18n from '../../i18n';
import { RowAction } from '../RowAction';

import './index.less';

/** GraphFrame is the card a graph sits in, with its zoom, which begins at start. */
export const GraphFrame = (props: { start?: number; children: (zoom: number) => React.ReactNode }) => {
  const [zoom, setZoom] = useState(props.start || 1);
  const by = (step: number) => setZoom(Math.round((zoom + step) * 10) / 10);
  return (
    <div className="graph-frame">
      <div className="graph-zoom">
        <RowAction icon={<AiOutlineMinus />} label="Zoom out" disabled={zoom <= 0.5} onClick={() => by(-0.1)} />
        <button
          type="button"
          className="graph-zoom-level"
          title={i18n.t('Reset zoom').toString()}
          onClick={() => setZoom(1)}
        >
          {Math.round(zoom * 100)}%
        </button>
        <RowAction icon={<IoMdAdd />} label="Zoom in" disabled={zoom >= 2} onClick={() => by(0.1)} />
      </div>
      <div className="graph-container">{props.children(zoom)}</div>
    </div>
  );
};
