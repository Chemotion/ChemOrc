// The periodicity table of the backup jobs comes from the API (job, then
// period word, to cron expression); these helpers match, name and look up
// periods in it so the dashboard and the CLI agree.

const ORDER = ["hourly", "daily", "weekly", "monthly"];
const WEEKDAYS = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];

// periodNames lists the periods of a job in order, from hourly to monthly.
export function periodNames(periods, job) {
  return Object.keys(periods?.[job] || {}).sort((a, b) => ORDER.indexOf(a) - ORDER.indexOf(b));
}

// periodCron is the cron expression of a job's period ("" if unknown).
export function periodCron(periods, job, period) {
  return periods?.[job]?.[period] || "";
}

// periodOf names the period a cron expression is for a job: "disabled" when
// the job is off, "custom" when it matches none.
export function periodOf(periods, job, cron, enabled) {
  if (!enabled) return "disabled";
  return periodNames(periods, job).find((p) => periods[job][p] === cron) || "custom";
}

const two = (n) => String(n).padStart(2, "0");

// periodWhen says when a period runs, from its cron expression: "at 4:00",
// "Sunday at 2:00", "day 1 at 3:00", "at :45" ("" if unknown).
export function periodWhen(periods, job, period) {
  const f = periodCron(periods, job, period).split(" ");
  if (f.length !== 5) return "";
  const [min, hour, dom, , dow] = f;
  if (hour === "*") return `at :${two(min)}`;
  const at = `${hour}:${two(min)}`;
  if (dow !== "*") return `${WEEKDAYS[Number(dow) % 7]} at ${at}`;
  if (dom !== "*") return `day ${dom} at ${at}`;
  return `at ${at}`;
}

// periodLabel renders an option label such as "Daily (at 4:00)".
export function periodLabel(periods, job, period) {
  const word = period.charAt(0).toUpperCase() + period.slice(1);
  const when = periodWhen(periods, job, period);
  return when ? `${word} (${when})` : word;
}
