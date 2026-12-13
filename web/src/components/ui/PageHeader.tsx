import { Fragment, type ComponentType, type ReactNode, type Ref } from 'react';
import type { IconProps } from './icons';
import styles from './PageHeader.module.scss';

/** Page title with its icon, a one-line description or a mono meta line,
 * and the page actions on the right. */
export function PageHeader({
  title,
  ref,
  icon: Mark,
  description,
  meta = [],
  actions,
}: {
  title: ReactNode;
  ref?: Ref<HTMLElement>;
  icon?: ComponentType<IconProps>;
  description?: string;
  meta?: ReactNode[];
  actions?: ReactNode;
}) {
  const items = meta.filter(Boolean);
  return (
    <header ref={ref} className={styles.header}>
      <div className={styles.copy}>
        <h1 className={styles.title} data-reveal>
          {Mark && (
            <span className={styles.titleIcon}>
              <Mark size={22} />
            </span>
          )}
          {title}
        </h1>
        {description && <p className={styles.description}>{description}</p>}
        {items.length > 0 && (
          <p className={styles.meta} data-reveal>
            {items.map((item, index) => (
              <Fragment key={index}>
                {index > 0 && (
                  <span className={styles.metaDot} aria-hidden="true">
                    ·
                  </span>
                )}
                <span>{item}</span>
              </Fragment>
            ))}
          </p>
        )}
      </div>
      {actions && (
        <div className={styles.actions} data-reveal>
          {actions}
        </div>
      )}
    </header>
  );
}
