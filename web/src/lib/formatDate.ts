import type { Locale } from './api/types';

export interface FormattedDate {
  display: string;
  utcIso: string;
  dateTime: string;
}

export function formatLocalDateTime(raw: string, locale: Locale): FormattedDate {
  if (!raw) {
    return { display: '—', utcIso: '', dateTime: '' };
  }
  const d = new Date(raw);
  if (Number.isNaN(d.getTime())) {
    return { display: raw, utcIso: raw, dateTime: '' };
  }
  const formatter = new Intl.DateTimeFormat(locale, {
    dateStyle: 'medium',
    timeStyle: 'short',
  });
  return {
    display: formatter.format(d),
    utcIso: d.toISOString(),
    dateTime: d.toISOString(),
  };
}
