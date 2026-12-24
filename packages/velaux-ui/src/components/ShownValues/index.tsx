import { Button, Table } from '@alifd/next';
import type { UIParam } from '@velaux/data';
import React, { useState } from 'react';

import i18n from '../../i18n';
import { locale } from '../../utils/locale';
import { rowsOf, shownSections, shownText } from '../../utils/shownValues';
import { Translation } from '../Translation';

import './index.less';

const t = (s: string) => i18n.t(s).toString();

type Props = { params: UIParam[]; values: Record<string, any> };

const Value = ({ param, value }: { param: UIParam; value: any }) => {
  const sub = param.subParameters || [];
  if (sub.length && (Array.isArray(value) || param.uiType === 'StructMap')) {
    const rows = rowsOf(param, value);
    if (param.style?.format === 'table') {
      return (
        <Table dataSource={rows} size="small" locale={locale().Table}>
          {param.uiType === 'StructMap' && <Table.Column title={t('Name')} dataIndex="title" />}
          {sub.map((c) => (
            <Table.Column
              key={c.jsonKey}
              title={c.label || c.jsonKey}
              cell={(_: any, __: number, row: { values: Record<string, any> }) => (
                <Value param={c} value={row.values[c.jsonKey]} />
              )}
            />
          ))}
        </Table>
      );
    }
    return (
      <>
        {rows.map((r, i) => (
          <div className="shown-item" key={`${r.title}-${i}`}>
            <span className="shown-item-title">{r.title}</span>
            <ShownValues params={sub} values={r.values} />
          </div>
        ))}
      </>
    );
  }
  if (sub.length && value && typeof value === 'object') {
    return (
      <div className="shown-item">
        <ShownValues params={sub} values={value} />
      </div>
    );
  }
  if (Array.isArray(value) || (value && typeof value === 'object')) {
    const list = Array.isArray(value)
      ? value.map((v) => shownText(param, v))
      : Object.keys(value).map((k) => `${k}: ${shownText(param, value[k])}`);
    return (
      <span className="shown-tags">
        {list.map((x, i) => (
          <span className="access-tag" key={`${x}-${i}`}>
            {x}
          </span>
        ))}
      </span>
    );
  }
  const text = shownText(param, value);
  return text.includes('\n') ? <pre>{text}</pre> : <span>{typeof value === 'boolean' ? t(text) : text}</span>;
};

/** ShownValues are settings to read and not to change, laid out by the +ui: hints their form is: labels, order, sections,
 * what is advanced, choices by their labels, tables, and where to learn more. */
export const ShownValues = ({ params, values }: Props) => {
  const [advanced, setAdvanced] = useState(false);
  const set = params.filter((p) => values[p.jsonKey] !== undefined);
  const more = set.filter((p) => p.style?.advanced);
  return (
    <div className="shown-values">
      {shownSections(set.filter((p) => advanced || !p.style?.advanced)).map((s) => (
        <React.Fragment key={s.name}>
          {s.name && <div className="shown-section">{t(s.name)}</div>}
          {s.params.map((p) => (
            <div className="shown-value" key={p.jsonKey}>
              <span className="shown-label" title={p.description}>
                {t(p.label || p.jsonKey)}
              </span>
              <div>
                <Value param={p} value={values[p.jsonKey]} />
                {p.style?.docs && (
                  <a href={p.style.docs} target="_blank" rel="noopener noreferrer">
                    <Translation>Learn more</Translation>
                  </a>
                )}
              </div>
            </div>
          ))}
        </React.Fragment>
      ))}
      {more.length > 0 && (
        <Button text type="primary" onClick={() => setAdvanced(!advanced)}>
          <Translation>{advanced ? 'Hide Advanced' : 'Show Advanced'}</Translation>
        </Button>
      )}
    </div>
  );
};
