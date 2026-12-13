import { expect, test } from 'bun:test';
import { parse } from 'yaml';
import { runVisualConfig } from './helpers/visualConfig';

test('scalar reads follow aliases and retain distinct string, integer and boolean coercions', () => {
  const config = runVisualConfig(`
headers: &headers {timeout: 30, os: linux, stabilize-device-profile: 'false'}
upstream: {claude: {header-defaults: *headers}}
server: {host: 123, port: 0}
`);
  expect(config.visualValues).toMatchObject({
    host: '',
    port: '0',
    claudeHeaderTimeout: '',
    claudeHeaderOs: 'linux',
    claudeHeaderStabilizeDeviceProfile: true,
  });
  expect(config.visualDirty).toBe(false);
});

test('reverting one scalar leaves other edits dirty and preserves newer siblings and comments', () => {
  const yaml = `server:
  host: old # address
  port: 8000 # listener
  tls:
    cert: old.pem # certificate
    future: keep # extension
routing: null
`;
  const config = runVisualConfig(yaml, [
    { host: 'new', port: '9000', tlsCert: '  ', requestRetry: '0' },
    { host: 'old' },
  ]);
  expect(config.visualDirtyFields).toEqual(new Set(['port', 'tlsCert', 'requestRetry']));
  const output = config.applyVisualChangesToYaml(yaml.replace('host: old', 'host: latest'));
  expect(parse(output)).toEqual({
    server: { host: 'latest', port: 9000, tls: { cert: '', future: 'keep' } },
    routing: { retry: { 'request-retry': 0 } },
  });
  for (const comment of ['address', 'listener', 'certificate', 'extension']) {
    expect(output).toContain(`# ${comment}`);
  }
});

test('clearing against a newer document does not recreate absent keys or optional defaults', () => {
  const config = runVisualConfig(
    `
server: {tls: {key: key.pem}}
management: {secret-key: old}
multimedia: {disable-image-generation: chat}
oauth: {providers: {antigravity: {signature-cache-enabled: false}}}
routing: {retry: {request-retry: 4}}
`,
    [
      {
        tlsKey: '',
        rmSecretKey: '',
        disableImageGeneration: 'false',
        antigravitySignatureCacheEnabled: true,
        requestRetry: '',
        wsAuth: false,
      },
    ]
  );
  expect(parse(config.applyVisualChangesToYaml('routing: {retry: {request-retry: 4}}'))).toEqual({
    oauth: { providers: { aistudio: { 'ws-auth': false } } },
  });
});
