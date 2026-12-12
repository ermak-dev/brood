import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  useOAuthEditor,
  useOAuthEditorNavigation,
} from '@/features/authFiles/hooks/useOAuthEditor';
import { useTranslation } from 'react-i18next';
import { Card } from '@/components/ui/Card';
import { Button } from '@/components/ui/Button';
import { EmptyState } from '@/components/ui/EmptyState';
import { IconInfo, IconNetwork, IconPlus } from '@/components/ui/icons';
import { OAuthEditorProviderCard } from '@/features/authFiles/components/OAuthEditorProviderCard';
import { OAuthAliasMappingRow } from '@/features/authFiles/components/OAuthAliasMappingRow';
import { SecondaryScreenShell } from '@/components/common/SecondaryScreenShell';
import { useDraftRecovery } from '@/hooks/useDraftRecovery';
import { useAuthStore, useNotificationStore } from '@/stores';
import { authFilesApi } from '@/services/api';
import { normalizeProviderKey } from '@/features/authFiles/constants';
import {
  getModelAliasDraftSignature,
  isOAuthEditorDirty,
  parseModelAliasDraft,
} from '@/features/authFiles/oauthEditorState';
import type { OAuthModelAliasEntry } from '@/types';
import { generateId } from '@/utils/helpers';
import styles from '@/features/authFiles/components/OAuthEditor.module.scss';

type OAuthModelMappingFormEntry = OAuthModelAliasEntry & { id: string };

const buildEmptyMappingEntry = (): OAuthModelMappingFormEntry => ({
  id: generateId(),
  name: '',
  alias: '',
  fork: true,
});

const normalizeMappingEntries = (
  entries?: OAuthModelAliasEntry[]
): OAuthModelMappingFormEntry[] => {
  if (!Array.isArray(entries) || entries.length === 0) {
    return [buildEmptyMappingEntry()];
  }
  return entries.map((entry) => ({
    id: generateId(),
    name: entry.name ?? '',
    alias: entry.alias ?? '',
    fork: Boolean(entry.fork),
    forceMapping: entry.forceMapping,
  }));
};

export function AuthFilesOAuthModelAliasEditPage() {
  const { t } = useTranslation();
  const { showNotification } = useNotificationStore();
  const connectionStatus = useAuthStore((state) => state.connectionStatus);
  const disableControls = connectionStatus !== 'connected';

  const {
    provider,
    setProvider,
    initialProviderKey,
    resolvedProviderKey,
    providerOptions,
    modelAlias,
    initialLoading,
    initialLoadError,
    baselineReady,
    unsupported: modelAliasUnsupported,
    loadInitialData,
    modelsList,
    modelsLoading,
    modelsError,
  } = useOAuthEditor('alias');
  const [mappings, setMappings] = useState<OAuthModelMappingFormEntry[]>([
    buildEmptyMappingEntry(),
  ]);
  const [saving, setSaving] = useState(false);

  const isEditing = useMemo(() => {
    if (!resolvedProviderKey) return false;
    return Object.prototype.hasOwnProperty.call(modelAlias, resolvedProviderKey);
  }, [modelAlias, resolvedProviderKey]);
  const baselineMappingsSignature = useMemo(
    () => getModelAliasDraftSignature(modelAlias[resolvedProviderKey] ?? []),
    [modelAlias, resolvedProviderKey]
  );
  const mappingsSignature = useMemo(() => getModelAliasDraftSignature(mappings), [mappings]);
  const contentDirty = baselineMappingsSignature !== mappingsSignature;
  const isDirty = isOAuthEditorDirty(
    initialProviderKey,
    provider,
    baselineMappingsSignature,
    mappingsSignature
  );
  // Алиасы моделей не секретны: черновик переживает и перезагрузку вкладки.
  const { discard: discardDraft } = useDraftRecovery({
    key: resolvedProviderKey ? `oauth-model-alias:${resolvedProviderKey}` : '',
    ready: baselineReady && !initialLoading,
    persistence: 'session',
    read: () =>
      contentDirty
        ? mappings.map(({ name, alias, fork, forceMapping }) => ({
            name,
            alias,
            fork,
            forceMapping,
          }))
        : null,
    parse: (value) => parseModelAliasDraft(value, baselineMappingsSignature),
    restore: (entries) => setMappings(normalizeMappingEntries(entries)),
  });
  const { allowNextNavigation, handleBack, swipeRef, updateProvider } = useOAuthEditorNavigation({
    setProvider,
    resolvedProviderKey,
    contentDirty,
    isDirty,
    discardDraft,
  });
  const title = isEditing
    ? t('oauth_model_alias.edit_title', { provider: provider.trim() || resolvedProviderKey })
    : t('oauth_model_alias.add_title');
  const headerHint = useMemo(() => {
    if (!provider.trim()) {
      return t('oauth_model_alias.provider_hint');
    }
    if (modelsLoading) {
      return t('oauth_model_alias.model_source_loading');
    }
    if (modelsError === 'unsupported') {
      return t('oauth_model_alias.model_source_unsupported');
    }
    return t('oauth_model_alias.model_source_loaded', { count: modelsList.length });
  }, [modelsError, modelsList.length, modelsLoading, provider, t]);

  useEffect(() => {
    if (!resolvedProviderKey) {
      setMappings([buildEmptyMappingEntry()]);
      return;
    }
    const existing = modelAlias[resolvedProviderKey] ?? [];
    setMappings(normalizeMappingEntries(existing));
  }, [modelAlias, resolvedProviderKey]);

  const updateMappingEntry = useCallback(
    (index: number, field: keyof OAuthModelAliasEntry, value: string | boolean) => {
      setMappings((prev) =>
        prev.map((entry, idx) => (idx === index ? { ...entry, [field]: value } : entry))
      );
    },
    []
  );

  const addMappingEntry = useCallback(() => {
    setMappings((prev) => [...prev, buildEmptyMappingEntry()]);
  }, []);

  const removeMappingEntry = useCallback((index: number) => {
    setMappings((prev) => {
      const next = prev.filter((_, idx) => idx !== index);
      return next.length ? next : [buildEmptyMappingEntry()];
    });
  }, []);

  const handleSave = useCallback(async () => {
    const channel = normalizeProviderKey(provider);
    if (!channel) {
      showNotification(t('oauth_model_alias.provider_required'), 'error');
      return;
    }

    const seenAlias = new Set<string>();
    let hasDuplicateAlias = false;
    const normalized = mappings
      .map((entry) => {
        const name = String(entry.name ?? '').trim();
        const alias = String(entry.alias ?? '').trim();
        if (!name || !alias) return null;
        const aliasKey = alias.toLowerCase();
        if (seenAlias.has(aliasKey)) {
          hasDuplicateAlias = true;
          return null;
        }
        seenAlias.add(aliasKey);
        const normalizedEntry: OAuthModelAliasEntry = { name, alias };
        if (entry.fork) normalizedEntry.fork = true;
        if (typeof entry.forceMapping === 'boolean') {
          normalizedEntry.forceMapping = entry.forceMapping;
        }
        return normalizedEntry;
      })
      .filter(Boolean) as OAuthModelAliasEntry[];

    if (hasDuplicateAlias) {
      showNotification(t('oauth_model_alias.duplicate_alias'), 'error');
      return;
    }

    setSaving(true);
    try {
      if (normalized.length) {
        await authFilesApi.saveOauthModelAlias(channel, normalized);
      } else if (isEditing) {
        await authFilesApi.deleteOauthModelAlias(channel);
      }
      showNotification(t('oauth_model_alias.save_success'), 'success');
      discardDraft();
      allowNextNavigation();
      handleBack();
    } catch (err: unknown) {
      const errorMessage = err instanceof Error ? err.message : '';
      showNotification(`${t('oauth_model_alias.save_failed')}: ${errorMessage}`, 'error');
    } finally {
      setSaving(false);
    }
  }, [
    allowNextNavigation,
    discardDraft,
    handleBack,
    isEditing,
    mappings,
    provider,
    showNotification,
    t,
  ]);

  const canSave =
    !disableControls &&
    !saving &&
    baselineReady &&
    !modelAliasUnsupported &&
    initialLoadError === null;

  return (
    <SecondaryScreenShell
      ref={swipeRef}
      title={title}
      onBack={handleBack}
      backLabel={t('common.back')}
      backAriaLabel={t('common.back')}
      contentClassName={styles.pageContent}
      topBarClassName={styles.topBar}
      rightAction={
        <Button size="sm" onClick={handleSave} loading={saving} disabled={!canSave}>
          {t('oauth_model_alias.save')}
        </Button>
      }
      isLoading={initialLoading}
      loadingLabel={t('common.loading')}
    >
      {modelAliasUnsupported ? (
        <Card>
          <EmptyState
            title={t('oauth_model_alias.upgrade_required_title')}
            description={t('oauth_model_alias.upgrade_required_desc')}
          />
        </Card>
      ) : initialLoadError !== null ? (
        <Card>
          <EmptyState
            title={t('notification.refresh_failed')}
            description={initialLoadError || t('notification.refresh_failed')}
            action={
              <Button variant="secondary" size="sm" onClick={() => void loadInitialData()}>
                {t('common.refresh')}
              </Button>
            }
          />
        </Card>
      ) : (
        <>
          <div className={styles.intro}>
            <span className={styles.introIcon}>
              <IconNetwork size={22} aria-hidden="true" />
            </span>
            <div>
              <h1 className={styles.introTitle}>{t('oauth_model_alias.title')}</h1>
              <p className={styles.description}>{t('oauth_model_alias.editor_description')}</p>
            </div>
          </div>

          <OAuthEditorProviderCard
            provider={provider}
            options={providerOptions}
            onChange={updateProvider}
            disabled={disableControls || saving}
            translationPrefix="oauth_model_alias"
          />

          <Card className={styles.settingsCard}>
            <div className={styles.editorHeader}>
              <div className={styles.sectionHeading}>
                <span className={styles.stepNumber} aria-hidden="true">
                  02
                </span>
                <div className={styles.headingCopy}>
                  <h2 className={styles.sectionTitle}>{t('oauth_model_alias.alias_label')}</h2>
                  <p className={styles.description}>{t('oauth_model_alias.mapping_hint')}</p>
                </div>
              </div>
              <Button
                variant="secondary"
                size="sm"
                onClick={addMappingEntry}
                disabled={disableControls || saving || modelAliasUnsupported}
              >
                <IconPlus size={14} aria-hidden="true" />
                {t('oauth_model_alias.add_alias')}
              </Button>
            </div>

            <div className={styles.catalogHint}>
              <IconInfo size={15} aria-hidden="true" />
              <p className={styles.description}>{headerHint}</p>
            </div>

            <div className={styles.mappingsBody}>
              {mappings.map((entry, index) => (
                <OAuthAliasMappingRow
                  key={entry.id}
                  entry={entry}
                  index={index}
                  options={modelsList.map((model) => ({
                    value: model.id,
                    label:
                      model.display_name && model.display_name !== model.id
                        ? model.display_name
                        : undefined,
                  }))}
                  disabled={disableControls || saving}
                  canRemove={mappings.length > 1}
                  onChange={(field, value) => updateMappingEntry(index, field, value)}
                  onRemove={() => removeMappingEntry(index)}
                />
              ))}
            </div>
          </Card>
        </>
      )}
    </SecondaryScreenShell>
  );
}
