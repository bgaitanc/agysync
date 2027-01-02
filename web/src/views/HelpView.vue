<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { apiClient } from '../lib/api/client';
import type { ManBlock, ManDocument, ManSection, ManSpan } from '../lib/api/types';
import { useI18n } from '../composables/useI18n';
import StatusBadge from '../components/StatusBadge.vue';

const props = defineProps<{
  version: string;
  goos: string;
  goarch: string;
  configPath: string;
  configExists: boolean;
}>();

const { t, locale } = useI18n();

const doc = ref<ManDocument | null>(null);
const loading = ref(false);
const errorMsg = ref('');
const searchQuery = ref('');
const activeSectionId = ref('');

function spansToText(spans?: ManSpan[]): string {
  if (!spans) return '';
  return spans.map((s) => s.text).join('');
}

function blockMatches(blk: ManBlock, q: string): boolean {
  if (blk.heading && blk.heading.toLowerCase().includes(q)) return true;
  if (blk.term && spansToText(blk.term).toLowerCase().includes(q)) return true;
  if (blk.spans && spansToText(blk.spans).toLowerCase().includes(q)) return true;
  if (blk.lines && blk.lines.some((ln) => ln.toLowerCase().includes(q))) return true;
  return false;
}

const filteredSections = computed<ManSection[]>(() => {
  if (!doc.value) return [];
  const q = searchQuery.value.trim().toLowerCase();
  if (!q) return doc.value.sections;

  const out: ManSection[] = [];
  for (const sec of doc.value.sections) {
    if (sec.heading.toLowerCase().includes(q)) {
      out.push(sec);
      continue;
    }
    const matchingBlocks = sec.blocks.filter((b) => blockMatches(b, q));
    if (matchingBlocks.length) {
      out.push({
        id: sec.id,
        heading: sec.heading,
        blocks: matchingBlocks,
      });
    }
  }
  return out;
});

async function loadManual() {
  loading.value = true;
  errorMsg.value = '';
  try {
    const res = await apiClient.getHelpMan(locale.value);
    doc.value = res;
    if (res.sections.length && !res.sections.some((s) => s.id === activeSectionId.value)) {
      activeSectionId.value = res.sections[0].id;
    }
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err);
  } finally {
    loading.value = false;
  }
}

function scrollToSection(id: string) {
  activeSectionId.value = id;
  const el = document.getElementById(`man-sec-${id}`);
  if (el) {
    el.scrollIntoView({ behavior: 'smooth', block: 'start' });
  }
}

watch(
  locale,
  () => {
    void loadManual();
  },
  { immediate: true }
);
</script>

<template>
  <div class="stack">
    <div>
      <h1>{{ t('help.title') }}</h1>
      <p class="muted">{{ t('help.subtitle') }}</p>
    </div>

    <!-- About Card -->
    <section class="card stack-sm">
      <div class="row">
        <h2>{{ t('help.aboutTitle') }}</h2>
        <div class="spacer" />
        <StatusBadge v-if="doc" variant="info" :label="t('help.manualBadge', { section: doc.section })" />
      </div>

      <div class="about-grid">
        <div class="about-item">
          <span class="about-label">{{ t('help.version') }}</span>
          <span class="mono">{{ props.version }}</span>
        </div>
        <div class="about-item">
          <span class="about-label">{{ t('help.platform') }}</span>
          <span class="mono">{{ props.goos }}/{{ props.goarch }}</span>
        </div>
        <div class="about-item">
          <span class="about-label">{{ t('help.locale') }}</span>
          <span class="mono">{{ locale.toUpperCase() }}</span>
        </div>
        <div class="about-item about-wide">
          <span class="about-label">{{ t('help.configPath') }}</span>
          <span class="mono">
            {{ props.configExists ? props.configPath : t('help.notInitialized') }}
          </span>
        </div>
      </div>

      <p class="muted" style="font-size: 12.5px">{{ t('help.securityNote') }}</p>
    </section>

    <div v-if="errorMsg" class="banner banner-error">{{ errorMsg }}</div>
    <div v-else-if="loading && !doc" class="empty-state">{{ t('status.loading') }}</div>

    <!-- Manual Viewer -->
    <div v-else-if="doc" class="manual-layout">
      <aside class="card manual-toc">
        <h3>{{ t('help.tocTitle') }}</h3>
        <div class="toc-list">
          <button
            v-for="sec in filteredSections"
            :key="sec.id"
            class="toc-item"
            :class="{ active: activeSectionId === sec.id }"
            @click="scrollToSection(sec.id)"
          >
            {{ sec.heading }}
          </button>
        </div>
      </aside>

      <section class="card manual-body stack">
        <div class="row">
          <input
            v-model="searchQuery"
            class="input"
            style="max-width: 360px"
            :placeholder="t('help.searchPlaceholder')"
          />
          <span v-if="searchQuery.trim()" class="muted" style="font-size: 12.5px">
            {{ t('help.matchesCount', { n: filteredSections.length }) }}
          </span>
        </div>

        <div v-if="!filteredSections.length" class="empty-state">
          {{ t('help.noMatches') }}
        </div>

        <article
          v-for="sec in filteredSections"
          :id="`man-sec-${sec.id}`"
          :key="sec.id"
          class="man-section"
        >
          <h2 class="man-heading">{{ sec.heading }}</h2>

          <template v-for="(blk, idx) in sec.blocks" :key="idx">
            <h3 v-if="blk.type === 'subheading'" class="man-subheading">
              {{ blk.heading }}
            </h3>

            <p v-else-if="blk.type === 'paragraph'" class="man-para">
              <template v-for="(sp, si) in blk.spans ?? []" :key="si">
                <strong v-if="sp.style === 'bold'">{{ sp.text }}</strong>
                <em v-else-if="sp.style === 'italic'">{{ sp.text }}</em>
                <span v-else>{{ sp.text }}</span>
              </template>
            </p>

            <dl v-else-if="blk.type === 'definition'" class="man-def">
              <dt class="man-term">
                <template v-for="(sp, si) in blk.term ?? []" :key="si">
                  <strong v-if="sp.style === 'bold'">{{ sp.text }}</strong>
                  <em v-else-if="sp.style === 'italic'">{{ sp.text }}</em>
                  <span v-else>{{ sp.text }}</span>
                </template>
              </dt>
              <dd class="man-desc">
                <template v-for="(sp, si) in blk.spans ?? []" :key="si">
                  <strong v-if="sp.style === 'bold'">{{ sp.text }}</strong>
                  <em v-else-if="sp.style === 'italic'">{{ sp.text }}</em>
                  <span v-else>{{ sp.text }}</span>
                </template>
              </dd>
            </dl>

            <pre v-else-if="blk.type === 'code'" class="code-block"><code>{{ (blk.lines ?? []).join('\n') }}</code></pre>
          </template>
        </article>
      </section>
    </div>
  </div>
</template>

<style scoped>
.about-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
  gap: 10px 18px;
}
.about-item {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.about-wide {
  grid-column: 1 / -1;
}
.about-label {
  font-size: 11.5px;
  text-transform: uppercase;
  letter-spacing: 0.04em;
  color: var(--text-muted);
  font-weight: 600;
}
.manual-layout {
  display: grid;
  grid-template-columns: 220px 1fr;
  gap: 16px;
  align-items: start;
}
.manual-toc {
  position: sticky;
  top: 16px;
  padding: 14px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.toc-list {
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.toc-item {
  border: none;
  background: transparent;
  color: var(--text-muted);
  text-align: left;
  padding: 5px 8px;
  border-radius: var(--radius-sm);
  font-size: 12.5px;
  cursor: pointer;
}
.toc-item:hover { background: var(--bg-muted); color: var(--text); }
.toc-item.active {
  background: var(--accent-soft);
  color: var(--accent);
  font-weight: 600;
}
.manual-body {
  min-width: 0;
}
.man-section {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding-bottom: 16px;
  border-bottom: 1px solid var(--border);
  scroll-margin-top: 18px;
}
.man-section:last-child {
  border-bottom: none;
  padding-bottom: 0;
}
.man-heading {
  font-size: 16px;
  color: var(--accent);
  letter-spacing: 0.01em;
}
.man-subheading {
  font-size: 14px;
  margin-top: 6px;
  color: var(--cyan);
}
.man-para {
  margin: 0;
  line-height: 1.6;
}
.man-def {
  margin: 0;
  padding-left: 12px;
  border-left: 2px solid var(--border);
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.man-term {
  font-family: var(--font-mono);
  font-size: 12.5px;
}
.man-desc {
  margin: 0;
  padding-left: 10px;
  color: var(--text);
  line-height: 1.55;
  white-space: pre-line;
}
@media (max-width: 900px) {
  .manual-layout {
    grid-template-columns: 1fr;
  }
  .manual-toc {
    position: static;
  }
  .toc-list {
    flex-direction: row;
    flex-wrap: wrap;
  }
}
</style>
