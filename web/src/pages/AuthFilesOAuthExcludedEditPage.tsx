import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  useOAuthEditor,
  useOAuthEditorNavigation,
} from '@/features/authFiles/hooks/useOAuthEditor';
import { useTranslation } from 'react-i18next';
import { Card } from '@/components/ui/Card';
import { Button } from '@/components/ui/Button';
import { EmptyState } from '@/components/ui/EmptyState';
import { IconEyeOff, IconNetwork } from '@/components/ui/icons';
import { OAuthEditorProviderCard } from '@/features/authFiles/components/OAuthEditorProviderCard';
import {
  ExcludedModelsPicker,
  normalizeExcludedRules,
  type ExcludedModelsCatalogState,
} from '@/components/excludedModels';
import { SecondaryScreenShell } from '@/components/common/SecondaryScreenShell';
import { useDraftRecovery } from '@/hooks/useDraftRecovery';
import { useAuthStore, useNotificationStore } from '@/stores';
import { authFilesApi } from '@/services/api';
import { normalizeProviderKey } from '@/features/authFiles/constants';
import {
  getStringSetSignature,
  isOAuthEditorDirty,
  parseExcludedModelsDraft,
} from '@/features/authFiles/oauthEditorState';

import styles from '@/features/authFiles/components/OAuthEditor.module.scss';

export function AuthFilesOAuthExcludedEditPage() {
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
    excluded,
    initialLoading,
    initialLoadError,
    baselineReady,
    unsupported: excludedUnsupported,
    loadInitialData,
    modelsList,
    modelsLoading,
    modelsError,
  } = useOAuthEditor('excluded');
  const [selectedModels, setSelectedModels] = useState<Set<string>>(new Set());
  const [saving, setSaving] = useState(false);

  const isEditing = useMemo(() => {
    if (!resolvedProviderKey) return false;
    return Object.prototype.hasOwnProperty.call(excluded, resolvedProviderKey);
  }, [excluded, resolvedProviderKey]);
  const baselineModelsSignature = useMemo(
    () => getStringSetSignature(normalizeExcludedRules(excluded[resolvedProviderKey] ?? [])),
    [excluded, resolvedProviderKey]
  );
  /** 规则集就是选中集本身——「待添加的自定义规则」随 Add 按钮一起消失了。 */
  const effectiveRules = useMemo(() => normalizeExcludedRules(selectedModels), [selectedModels]);
  const effectiveRulesSignature = useMemo(
    () => getStringSetSignature(effectiveRules),
    [effectiveRules]
  );
  const contentDirty = baselineModelsSignature !== effectiveRulesSignature;
  const candidates = useMemo(
    () => modelsList.map((model) => ({ id: model.id, displayName: model.display_name })),
    [modelsList]
  );
  const catalogState: ExcludedModelsCatalogState = modelsLoading
    ? 'loading'
    : modelsError === 'unsupported'
      ? 'unavailable'
      : 'ready';
  const isDirty = isOAuthEditorDirty(
    initialProviderKey,
    provider,
    baselineModelsSignature,
    effectiveRulesSignature
  );
  // Правила исключения моделей не секретны: черновик переживает и перезагрузку вкладки.
  const { discard: discardDraft } = useDraftRecovery({
    key: resolvedProviderKey ? `oauth-excluded:${resolvedProviderKey}` : '',
    ready: baselineReady && !initialLoading,
    persistence: 'session',
    read: () => (contentDirty ? effectiveRules : null),
    parse: (value) => parseExcludedModelsDraft(value, baselineModelsSignature),
    restore: (rules) => setSelectedModels(new Set(normalizeExcludedRules(rules))),
  });
  const { allowNextNavigation, handleBack, swipeRef, updateProvider } = useOAuthEditorNavigation({
    setProvider,
    resolvedProviderKey,
    contentDirty,
    isDirty,
    discardDraft,
  });
  const title = useMemo(() => {
    if (isEditing) {
      return t('oauth_excluded.edit_title', { provider: provider.trim() || resolvedProviderKey });
    }
    return t('oauth_excluded.add_title');
  }, [isEditing, provider, resolvedProviderKey, t]);

  useEffect(() => {
    if (!resolvedProviderKey) {
      setSelectedModels(new Set());
      return;
    }
    const existing = excluded[resolvedProviderKey] ?? [];
    setSelectedModels(new Set(normalizeExcludedRules(existing)));
  }, [excluded, resolvedProviderKey]);

  const handleRulesChange = useCallback((next: string[]) => {
    setSelectedModels(new Set(next));
  }, []);

  const handleSave = useCallback(async () => {
    const normalizedProvider = normalizeProviderKey(provider);
    if (!normalizedProvider) {
      showNotification(t('oauth_excluded.provider_required'), 'error');
      return;
    }

    const models = effectiveRules;
    setSaving(true);
    try {
      if (models.length) {
        await authFilesApi.saveOauthExcludedModels(normalizedProvider, models);
      } else if (isEditing) {
        await authFilesApi.deleteOauthExcludedEntry(normalizedProvider);
      }
      showNotification(t('oauth_excluded.save_success'), 'success');
      discardDraft();
      allowNextNavigation();
      handleBack();
    } catch (err: unknown) {
      const errorMessage = err instanceof Error ? err.message : '';
      showNotification(`${t('oauth_excluded.save_failed')}: ${errorMessage}`, 'error');
    } finally {
      setSaving(false);
    }
  }, [
    allowNextNavigation,
    discardDraft,
    effectiveRules,
    handleBack,
    isEditing,
    provider,
    showNotification,
    t,
  ]);

  const canSave =
    !disableControls &&
    !saving &&
    baselineReady &&
    !excludedUnsupported &&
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
          {t('oauth_excluded.save')}
        </Button>
      }
      isLoading={initialLoading}
      loadingLabel={t('common.loading')}
    >
      {excludedUnsupported ? (
        <Card>
          <EmptyState
            title={t('oauth_excluded.upgrade_required_title')}
            description={t('oauth_excluded.upgrade_required_desc')}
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
              <IconEyeOff size={22} aria-hidden="true" />
            </span>
            <div>
              <h1 className={styles.introTitle}>{t('oauth_excluded.title')}</h1>
              <p className={styles.description}>{t('oauth_excluded.editor_description')}</p>
            </div>
          </div>

          <OAuthEditorProviderCard
            provider={provider}
            options={providerOptions}
            onChange={updateProvider}
            disabled={disableControls || saving}
            translationPrefix="oauth_excluded"
          />

          <Card className={styles.settingsCard}>
            <div className={styles.editorHeader}>
              <div className={styles.sectionHeading}>
                <span className={styles.stepNumber} aria-hidden="true">
                  02
                </span>
                <div className={styles.headingCopy}>
                  <h2 className={styles.sectionTitle} id="oauth-excluded-models-label">
                    {t('oauth_excluded.models_label')}
                  </h2>
                  <p className={styles.description}>{t('oauth_excluded.models_hint')}</p>
                </div>
              </div>
              {resolvedProviderKey && (
                <span className={styles.countBadge}>
                  {t('excluded_models.trigger_summary_rules', { n: effectiveRules.length })}
                </span>
              )}
            </div>
            <div className={styles.editorBody}>
              {resolvedProviderKey ? (
                <ExcludedModelsPicker
                  value={effectiveRules}
                  onChange={handleRulesChange}
                  candidates={candidates}
                  catalogState={catalogState}
                  disabled={disableControls || saving}
                  labelledBy="oauth-excluded-models-label"
                />
              ) : (
                <div className={styles.emptyModels}>
                  <IconNetwork size={24} aria-hidden="true" />
                  {t('oauth_excluded.provider_required')}
                </div>
              )}
            </div>
          </Card>
        </>
      )}
    </SecondaryScreenShell>
  );
}
