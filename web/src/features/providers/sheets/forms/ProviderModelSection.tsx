import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Collapsible } from '@/components/ui/Collapsible';
import { IconDownload } from '@/components/ui/icons';
import { mergeDiscoveredModels } from '../../modelEntries';
import type { ModelEntryInput, ProviderBrand } from '../../types';
import { ModelDiscoveryPanel } from './ModelDiscoveryPanel';
import { ModelEntriesEditor } from './ModelEntriesEditor';
import type { UseModelDiscoveryResult } from './useModelDiscovery';
import styles from './sharedForm.module.scss';

import { emptyModel } from './providerFormDraft';

interface ProviderModelSectionProps {
  label: string;
  description?: string;
  showCount?: boolean;
  brand: ProviderBrand;
  models: ModelEntryInput[];
  discovery?: UseModelDiscoveryResult;
  mutating: boolean;
  onChange: (update: (current: ModelEntryInput[]) => ModelEntryInput[]) => void;
}

export function ProviderModelSection({
  label,
  description,
  showCount,
  brand,
  models,
  discovery,
  mutating,
  onChange,
}: ProviderModelSectionProps) {
  const { t } = useTranslation();
  const [discoveryOpen, setDiscoveryOpen] = useState(false);
  const rows = models.length ? models : [emptyModel()];
  const editRows = (edit: (rows: ModelEntryInput[]) => ModelEntryInput[]) => {
    onChange((current) => edit(current.length ? current : [emptyModel()]));
  };
  const existingNames = useMemo(
    () => new Set(models.map((model) => model.name?.trim()).filter(Boolean)),
    [models]
  );

  const openDiscovery = () => {
    setDiscoveryOpen(true);
    if (discovery && !discovery.loading && !discovery.hasFetched) {
      void discovery.fetch();
    }
  };

  return (
    <Collapsible label={label} hint={showCount ? String(existingNames.size) : undefined}>
      <div className={styles.entriesList}>
        {description ? <p className={styles.sectionDesc}>{description}</p> : null}
        {discovery ? (
          <div className={styles.entriesToolbar}>
            <button
              type="button"
              className={styles.connectivityBtn}
              onClick={openDiscovery}
              disabled={mutating}
            >
              <IconDownload size={14} />
              <span>{t('providersPage.discovery.openButton')}</span>
            </button>
          </div>
        ) : null}
        {discovery && discoveryOpen ? (
          <ModelDiscoveryPanel
            loading={discovery.loading}
            error={discovery.error}
            models={discovery.models}
            hasFetched={discovery.hasFetched}
            existingNames={existingNames}
            mutating={mutating}
            onApply={(picked) => {
              if (picked.length) onChange((current) => mergeDiscoveredModels(current, picked));
            }}
            onReload={() => void discovery.fetch()}
            onClose={() => setDiscoveryOpen(false)}
          />
        ) : null}
        <ModelEntriesEditor
          providerBrand={brand}
          models={rows}
          supportsImage={brand === 'openaiCompatibility'}
          supportsThinking
          mutating={mutating}
          removeDisabled={rows.length <= 1}
          onUpdate={(index, patch) =>
            editRows((current) =>
              current.map((row, i) => (i === index ? { ...row, ...patch } : row))
            )
          }
          onAdd={() => editRows((current) => [...current, emptyModel()])}
          onRemove={(index) => editRows((current) => current.filter((_, i) => i !== index))}
        />
      </div>
    </Collapsible>
  );
}
