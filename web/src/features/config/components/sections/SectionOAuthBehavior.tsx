import { AdditionToggle } from '../fields/AdditionToggle';
import { useTranslation } from 'react-i18next';
import { Collapsible } from '@/components/ui/Collapsible';
import type { ConfigSectionProps } from '../../types';
import { CodexLiveICEServersEditor } from '../blocks/CodexLiveICEServersEditor';
import { getValidationMessage } from '../blocks/shared';
import { BlockSetting, FieldStack, SettingList, TextSetting } from '../fields/FieldPrimitives';

/** OAuth/file-backed provider behavior, independent of API-key provider configuration. */
export function SectionOAuthBehavior({
  values,
  validationErrors,
  disabled,
  onChange,
}: ConfigSectionProps) {
  const { t } = useTranslation();
  const toggleProps = { values, disabled, onChange };
  return (
    <Collapsible
      label={t('config_management.visual.additions.oauthTitle')}
      hint={t('config_management.visual.additions.oauthHint')}
    >
      <FieldStack>
        <SettingList title={t('config_management.visual.additions.claudeTitle')}>
          <AdditionToggle fieldId="claudeModelLevelCooling" {...toggleProps} />
          <AdditionToggle fieldId="claudeDisableCloakMode" {...toggleProps} />
          <AdditionToggle fieldId="claudeCodeDisableCloakingModelList" {...toggleProps} />
        </SettingList>

        <SettingList title={t('config_management.visual.additions.codexTitle')}>
          <AdditionToggle fieldId="codexDisableCloaking" {...toggleProps} />
          <AdditionToggle fieldId="codexModelLevelCooling" {...toggleProps} />
          <AdditionToggle fieldId="codexStreamBootstrapBuffering" {...toggleProps} />
          <TextSetting
            fieldId="codexStreamBootstrapTimeout"
            size="sm"
            label={t('config_management.visual.additions.codexStreamBootstrapTimeout.label')}
            description={t('config_management.visual.additions.codexStreamBootstrapTimeout.hint')}
            value={values.codexStreamBootstrapTimeout}
            onChange={(codexStreamBootstrapTimeout) => onChange({ codexStreamBootstrapTimeout })}
            disabled={disabled}
            error={getValidationMessage(t, validationErrors?.codexStreamBootstrapTimeout)}
          />
          <AdditionToggle fieldId="codexOptimizeMultiAgentV2" {...toggleProps} />
          <AdditionToggle fieldId="codexOrphanDelegationCompatibility" {...toggleProps} />
          <AdditionToggle fieldId="codexResponseSteering" {...toggleProps} />
        </SettingList>

        <SettingList title={t('config_management.visual.additions.antigravityTitle')}>
          <AdditionToggle fieldId="antigravityConnectionPoolEnabled" wide {...toggleProps} />
          <TextSetting
            fieldId="antigravityConnectionPoolIdleTimeout"
            size="sm"
            label={t(
              'config_management.visual.additions.antigravityConnectionPoolIdleTimeout.label'
            )}
            description={t(
              'config_management.visual.additions.antigravityConnectionPoolIdleTimeout.hint'
            )}
            value={values.antigravityConnectionPoolIdleTimeout}
            onChange={(antigravityConnectionPoolIdleTimeout) =>
              onChange({ antigravityConnectionPoolIdleTimeout })
            }
            disabled={disabled}
            error={getValidationMessage(t, validationErrors?.antigravityConnectionPoolIdleTimeout)}
          />
          <TextSetting
            fieldId="antigravityConnectionPoolMaxIdleConnsPerHost"
            size="sm"
            label={t(
              'config_management.visual.additions.antigravityConnectionPoolMaxIdleConnsPerHost.label'
            )}
            description={t(
              'config_management.visual.additions.antigravityConnectionPoolMaxIdleConnsPerHost.hint'
            )}
            type="number"
            value={values.antigravityConnectionPoolMaxIdleConnsPerHost}
            onChange={(antigravityConnectionPoolMaxIdleConnsPerHost) =>
              onChange({ antigravityConnectionPoolMaxIdleConnsPerHost })
            }
            disabled={disabled}
            error={getValidationMessage(
              t,
              validationErrors?.antigravityConnectionPoolMaxIdleConnsPerHost
            )}
          />
        </SettingList>

        <SettingList title={t('config_management.visual.additions.xaiTitle')}>
          <AdditionToggle fieldId="xaiInjectXSearch" {...toggleProps} />
        </SettingList>

        <SettingList
          title={t('config_management.visual.additions.liveRelayTitle')}
          description={t('config_management.visual.additions.liveRelayHint')}
        >
          <AdditionToggle fieldId="codexLiveMediaRelayEnabled" {...toggleProps} />
          <TextSetting
            fieldId="codexLiveMediaRelayMaxSessions"
            size="sm"
            label={t('config_management.visual.additions.codexLiveMediaRelayMaxSessions.label')}
            description={t(
              'config_management.visual.additions.codexLiveMediaRelayMaxSessions.hint'
            )}
            type="number"
            value={values.codexLiveMediaRelayMaxSessions}
            onChange={(codexLiveMediaRelayMaxSessions) =>
              onChange({ codexLiveMediaRelayMaxSessions })
            }
            disabled={disabled}
            error={getValidationMessage(t, validationErrors?.codexLiveMediaRelayMaxSessions)}
          />
          <AdditionToggle fieldId="codexLiveMediaRelayDisablePrivateRemoteIPs" {...toggleProps} />
          <TextSetting
            fieldId="codexLiveMediaRelayPublicIP"
            label={t('config_management.visual.additions.codexLiveMediaRelayPublicIP.label')}
            description={t('config_management.visual.additions.codexLiveMediaRelayPublicIP.hint')}
            value={values.codexLiveMediaRelayPublicIP}
            onChange={(codexLiveMediaRelayPublicIP) => onChange({ codexLiveMediaRelayPublicIP })}
            disabled={disabled}
            error={getValidationMessage(t, validationErrors?.codexLiveMediaRelayPublicIP)}
          />
          <TextSetting
            fieldId="codexLiveMediaRelayUDPPortMin"
            size="sm"
            label={t('config_management.visual.additions.codexLiveMediaRelayUDPPortMin.label')}
            description={t('config_management.visual.additions.codexLiveMediaRelayUDPPortMin.hint')}
            type="number"
            value={values.codexLiveMediaRelayUDPPortMin}
            onChange={(codexLiveMediaRelayUDPPortMin) =>
              onChange({ codexLiveMediaRelayUDPPortMin })
            }
            disabled={disabled}
            error={getValidationMessage(t, validationErrors?.codexLiveMediaRelayUDPPortMin)}
          />
          <TextSetting
            fieldId="codexLiveMediaRelayUDPPortMax"
            size="sm"
            label={t('config_management.visual.additions.codexLiveMediaRelayUDPPortMax.label')}
            description={t('config_management.visual.additions.codexLiveMediaRelayUDPPortMax.hint')}
            type="number"
            value={values.codexLiveMediaRelayUDPPortMax}
            onChange={(codexLiveMediaRelayUDPPortMax) =>
              onChange({ codexLiveMediaRelayUDPPortMax })
            }
            disabled={disabled}
            error={getValidationMessage(t, validationErrors?.codexLiveMediaRelayUDPPortMax)}
          />
          <BlockSetting
            fieldId="codexLiveMediaRelayICEServers"
            label={t('config_management.visual.additions.codexLiveMediaRelayICEServers.label')}
            description={t('config_management.visual.additions.codexLiveMediaRelayICEServers.hint')}
            error={getValidationMessage(t, validationErrors?.codexLiveMediaRelayICEServers)}
          >
            {({ describedBy, invalid }) => (
              <CodexLiveICEServersEditor
                value={values.codexLiveMediaRelayICEServers}
                disabled={disabled}
                describedBy={describedBy}
                invalid={invalid}
                onChange={(codexLiveMediaRelayICEServers) =>
                  onChange({ codexLiveMediaRelayICEServers })
                }
              />
            )}
          </BlockSetting>
        </SettingList>
      </FieldStack>
    </Collapsible>
  );
}
