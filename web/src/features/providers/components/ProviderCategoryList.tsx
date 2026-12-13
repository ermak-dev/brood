import { useTranslation } from 'react-i18next';
import { Select } from '@/components/ui/Select';
import { PROVIDER_LOGOS } from '../brandLogos';
import type { ProviderBrand, ProviderGroup } from '../types';
import styles from './ProviderCategoryList.module.scss';

interface ProviderCategoryListProps {
  compact?: boolean;
  groups: ProviderGroup[];
  activeBrand: ProviderBrand;
  onSelect: (brand: ProviderBrand) => void;
}

const QUICK_FILL_BRAND_ORDER: readonly ProviderBrand[] = ['fennoAI', 'qiniuCloud'];

const QUICK_FILL_BRANDS: ReadonlySet<ProviderBrand> = new Set(QUICK_FILL_BRAND_ORDER);

export function ProviderCategoryList({
  groups,
  activeBrand,
  onSelect,
  compact,
}: ProviderCategoryListProps) {
  const { t } = useTranslation();

  const quickFillGroups = groups
    .filter((g) => QUICK_FILL_BRANDS.has(g.id))
    .sort(
      (left, right) =>
        QUICK_FILL_BRAND_ORDER.indexOf(left.id) - QUICK_FILL_BRAND_ORDER.indexOf(right.id)
    );
  const providerGroups = groups.filter((g) => !QUICK_FILL_BRANDS.has(g.id));

  const counts = ({ resources }: ProviderGroup) =>
    t('providersPage.categories.activeCount', {
      active: resources.filter((item) => !item.disabled).length,
      total: resources.length,
    });

  if (compact) {
    return (
      <Select
        ariaLabel={t('providersPage.categories.title')}
        value={activeBrand}
        options={[...providerGroups, ...quickFillGroups].map((group) => {
          const parts = [t(`providersPage.providerNames.${group.id}`), counts(group)];
          if (QUICK_FILL_BRANDS.has(group.id)) parts.push(t('providersPage.categories.quickFill'));
          return { value: group.id, label: parts.join(' · ') };
        })}
        onChange={(value) => {
          const group = groups.find(({ id }) => id === value);
          if (group) onSelect(group.id);
        }}
      />
    );
  }

  const renderGroups = (items: ProviderGroup[]) => (
    <div className={styles.list}>
      {items.map((group) => {
        const active = group.id === activeBrand;
        const total = group.resources.length;
        const logo = PROVIDER_LOGOS[group.id];
        const itemClass = [
          styles.item,
          active ? styles.active : '',
          group.id === 'kimi' ? styles.itemKimi : '',
        ]
          .filter(Boolean)
          .join(' ');
        const logoClassName = [
          styles.logo,
          logo?.transparent ? styles.logoTransparent : '',
          logo?.themeSurface ? styles.logoThemeSurface : '',
          logo?.darkSrc ? styles.logoThemeLight : '',
          logo?.invertOnDark ? styles.logoInvertOnDark : '',
        ]
          .filter(Boolean)
          .join(' ');
        const darkLogoClassName = [
          styles.logo,
          logo?.transparent ? styles.logoTransparent : '',
          logo?.themeSurface ? styles.logoThemeSurface : '',
          styles.logoThemeDark,
        ]
          .filter(Boolean)
          .join(' ');

        return (
          <button
            key={group.id}
            type="button"
            className={itemClass}
            onClick={() => onSelect(group.id)}
            aria-current={active ? 'page' : undefined}
          >
            <span className={styles.itemLeft}>
              {logo ? (
                <>
                  <img src={logo.src} alt="" aria-hidden="true" className={logoClassName} />
                  {logo.darkSrc ? (
                    <img
                      src={logo.darkSrc}
                      alt=""
                      aria-hidden="true"
                      className={darkLogoClassName}
                    />
                  ) : null}
                </>
              ) : null}
              <span className={styles.itemText}>
                <span className={styles.itemTitle}>
                  {t(`providersPage.providerNames.${group.id}`)}
                </span>
                <span className={styles.itemSubtitle}>{counts(group)}</span>
              </span>
            </span>
            <span
              className={[
                styles.badge,
                total === 0 ? (group.id === 'kimi' ? styles.badgeKimi : styles.badgeAmber) : '',
              ]
                .filter(Boolean)
                .join(' ')}
            >
              {total}
            </span>
          </button>
        );
      })}
    </div>
  );

  return (
    <div className={styles.stack}>
      <aside className={styles.aside}>
        <p className={styles.eyebrow}>{t('providersPage.categories.title')}</p>
        {renderGroups(providerGroups)}
      </aside>
      {quickFillGroups.length > 0 && (
        <aside className={styles.aside}>
          <p className={styles.eyebrow}>{t('providersPage.categories.quickFill')}</p>
          {renderGroups(quickFillGroups)}
        </aside>
      )}
    </div>
  );
}
