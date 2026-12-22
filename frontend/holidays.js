// 国务院办公厅公布的全体公民放假调休安排。日期均为公历，起止日都计入假期。
// 每行依次为名称、开始、结束、相关补班日。按开始日期排序，不推算未来年份。
const periods = [
  // https://www.gov.cn/zhengce/zhengceku/202411/content_6986383.htm
  ['元旦', '2025-01-01', '2025-01-01'],
  ['春节', '2025-01-28', '2025-02-04', '2025-01-26', '2025-02-08'],
  ['清明节', '2025-04-04', '2025-04-06'],
  ['劳动节', '2025-05-01', '2025-05-05', '2025-04-27'],
  ['端午节', '2025-05-31', '2025-06-02'],
  ['国庆节、中秋节', '2025-10-01', '2025-10-08', '2025-09-28', '2025-10-11'],
  // https://www.gov.cn/zhengce/zhengceku/202511/content_7047091.htm
  ['元旦', '2026-01-01', '2026-01-03', '2026-01-04'],
  ['春节', '2026-02-15', '2026-02-23', '2026-02-14', '2026-02-28'],
  ['清明节', '2026-04-04', '2026-04-06'],
  ['劳动节', '2026-05-01', '2026-05-05', '2026-05-09'],
  ['端午节', '2026-06-19', '2026-06-21'],
  ['中秋节', '2026-09-25', '2026-09-27'],
  ['国庆节', '2026-10-01', '2026-10-07', '2026-09-20', '2026-10-10'],
  // https://www.gov.cn/zhengce/zhengceku/202611/content_7085102.htm
  ['元旦', '2027-01-01', '2027-01-03'],
  ['春节', '2027-02-05', '2027-02-13', '2027-01-31', '2027-02-14'],
  ['清明节', '2027-04-03', '2027-04-05'],
  ['劳动节', '2027-05-01', '2027-05-05', '2027-05-08'],
  ['端午节', '2027-06-09', '2027-06-09'],
  ['中秋节', '2027-09-15', '2027-09-15'],
  ['国庆节', '2027-10-01', '2027-10-07', '2027-09-26', '2027-10-09'],
]

const years = new Set()
const breaks = []
const workdays = new Map()
for (const [name, start, end, ...work] of periods) {
  years.add(start.slice(0, 4))
  breaks.push(Object.freeze({ name, type: 'rest', start, end }))
  for (const day of work) workdays.set(day, Object.freeze({ name, type: 'work', start, end }))
}

export function covered(day) {
  return years.has(day.slice(0, 4))
}

export function holiday(day) {
  return workdays.get(day) ?? breaks.find((h) => h.start <= day && day <= h.end) ?? null
}

export function nextHoliday(day) {
  return breaks.find((h) => h.start > day) ?? null
}
