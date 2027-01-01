// Display formats of the values a source reported. They format, never
// derive: a duration is shown only when the source gave one.

const MS_PER_SECOND = 1000;
const SECONDS_PER_MINUTE = 60;
const BYTES_PER_KIB = 1024;
const BYTES_PER_MIB = BYTES_PER_KIB * BYTES_PER_KIB;
const BYTES_PER_GIB = BYTES_PER_MIB * BYTES_PER_KIB;
/** Seconds and sizes show one decimal, rounded before the unit is chosen. */
const DECIMALS = 1;
const TENTHS = 10 ** DECIMALS;

const integer = new Intl.NumberFormat('en-US');

/** A count with thousands separators. */
export function formatCount(n: number): string {
  return integer.format(n);
}

/** A duration in milliseconds: "850 ms", "48.2 s", "3 min 05 s". */
export function formatDuration(ms: number): string {
  if (ms < MS_PER_SECOND) return `${formatCount(ms)} ms`;
  // 59.96 s shows as 1 min 00 s, not as 60.0 s.
  const seconds = toTenths(ms / MS_PER_SECOND);
  if (seconds < SECONDS_PER_MINUTE) return `${seconds.toFixed(DECIMALS)} s`;
  const whole = Math.floor(seconds);
  const minutes = Math.floor(whole / SECONDS_PER_MINUTE);
  const rest = String(whole % SECONDS_PER_MINUTE).padStart(2, '0');
  return `${formatCount(minutes)} min ${rest} s`;
}

/** A size in bytes: "512 B", "8 KiB", "1.5 MiB", "8 GiB". */
export function formatBytes(n: number): string {
  if (n < BYTES_PER_KIB) return `${formatCount(n)} B`;
  // A size that rounds to 1024 KiB shows as 1 MiB, and 1024 MiB as 1 GiB.
  const kib = toTenths(n / BYTES_PER_KIB);
  if (kib < BYTES_PER_KIB) return `${trim(kib)} KiB`;
  const mib = toTenths(n / BYTES_PER_MIB);
  if (mib < BYTES_PER_KIB) return `${trim(mib)} MiB`;
  return `${trim(toTenths(n / BYTES_PER_GIB))} GiB`;
}

function toTenths(n: number): number {
  return Math.round(n * TENTHS) / TENTHS;
}

function trim(n: number): string {
  return Number.isInteger(n) ? String(n) : n.toFixed(DECIMALS);
}

const clock = new Intl.DateTimeFormat('en-US', {
  year: 'numeric',
  month: 'short',
  day: 'numeric',
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
  timeZoneName: 'short',
});

/** An RFC 3339 time in the reader's time zone, to the minute:
 * "Oct 25, 2026, 09:00 UTC". A time that does not parse is shown as given. */
export function formatTime(time: string): string {
  const at = Date.parse(time);
  return Number.isNaN(at) ? time : clock.format(at);
}

/** The UTF-8 length of text, which the contract's byte limits count. */
export function utf8Length(text: string): number {
  return new TextEncoder().encode(text).length;
}
