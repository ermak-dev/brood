import { expect, test } from 'bun:test';
import { createInstance } from 'i18next';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { I18nextProvider } from 'react-i18next';
import { MemoryRouter } from 'react-router-dom';
import { PluginsPage } from '@/features/plugins/PluginsPage';
import { PluginStorePage } from '@/features/plugins/PluginStorePage';
import en from '@/i18n/locales/en.json';

const i18n = createInstance();
await i18n.init({ lng: 'en', resources: { en: { translation: en } } });

function renderPage(Page: typeof PluginsPage) {
  return renderToStaticMarkup(
    createElement(I18nextProvider, { i18n }, createElement(MemoryRouter, null, createElement(Page)))
  );
}

test('installed plugins show a page heading and store navigation while loading', () => {
  const html = renderPage(PluginsPage);
  const header = html.match(/<header\b.*?<\/header>/s)?.[0] ?? '';
  expect(header).toContain(`${en.plugin_management.title}</h1>`);
  expect(header).toContain(en.plugin_management.description);
  expect(html).toContain(en.plugin_store.title);
  expect(html).not.toContain('type="search"');
});

test('plugin store keeps the security note, search and filters below the page heading', () => {
  const html = renderPage(PluginStorePage);
  const header = html.match(/<header\b.*?<\/header>/s)?.[0] ?? '';
  expect(header).toContain(`${en.plugin_store.title}</h1>`);
  expect(header).toContain(en.plugin_store.description);
  expect(html).toContain('role="note"');
  expect(html).toContain(en.plugin_store.security_banner_title);
  expect(html).toContain(`aria-label="${en.plugin_store.search_label}"`);
  expect(html).toContain(`aria-label="${en.plugin_store.filter_label}"`);
});
