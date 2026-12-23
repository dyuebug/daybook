import { lunarStarts, solarDays } from './calendar-data.js'
import { add, date, diff } from '../../shared/dates.js'
import { holiday } from './holidays.js'

const terms =
  '小寒 大寒 立春 雨水 惊蛰 春分 清明 谷雨 立夏 小满 芒种 夏至 小暑 大暑 立秋 处暑 白露 秋分 寒露 霜降 立冬 小雪 大雪 冬至'.split(
    ' ',
  )
const months = '正 二 三 四 五 六 七 八 九 十 冬 腊'.split(' ')
const fixed = {
  '01-01': '元旦',
  '02-14': '情人节',
  '03-08': '妇女节',
  '03-12': '植树节',
  '04-22': '地球日',
  '05-01': '劳动节',
  '05-04': '青年节',
  '06-01': '儿童节',
  '07-01': '建党节',
  '08-01': '建军节',
  '09-10': '教师节',
  '10-01': '国庆节',
  '12-24': '平安夜',
  '12-25': '圣诞节',
}
const festivals = {
  '1-1': '春节',
  '1-15': '元宵节',
  '2-2': '龙抬头',
  '5-5': '端午节',
  '7-7': '七夕',
  '7-15': '中元节',
  '8-15': '中秋节',
  '9-9': '重阳节',
  '12-8': '腊八节',
}

function lunarDay(n) {
  if (n % 10 === 0) return ['', '初十', '二十', '三十'][n / 10]
  return ['初', '十', '廿'][Math.floor(n / 10)] + '一二三四五六七八九'[(n % 10) - 1]
}

function lunar(day) {
  // 用月初索引定位，闰月不重复庆祝同名月份的节日。
  let left = 0,
    right = lunarStarts.length
  while (left + 1 < right) {
    const mid = (left + right) >> 1
    if (lunarStarts[mid][0] <= day) left = mid
    else right = mid
  }
  const [start, month] = lunarStarts[left]
  const n = diff(day, start) + 1
  const name = (month < 0 ? '闰' : '') + months[Math.abs(month) - 1] + '月'
  const next = lunarStarts[right]
  const eve = next?.[1] === 1 && add(day, 1) === next[0]
  const year = +day.slice(0, 4) - (day.slice(5, 7) <= '02' && Math.abs(month) >= 11 ? 1 : 0)
  const stem = '甲乙丙丁戊己庚辛壬癸'[(year - 4) % 10]
  const branch = (year - 4) % 12
  return {
    year: stem + '子丑寅卯辰巳午未申酉戌亥'[branch] + '鼠牛虎兔龙蛇马羊猴鸡狗猪'[branch] + '年',
    date: name + lunarDay(n),
    short: n === 1 ? name : lunarDay(n),
    festival: eve ? '除夕' : festivals[month + '-' + n],
  }
}

export function almanac(day) {
  const [year, month, d] = day.split('-').map(Number)
  const days = solarDays[year]
  const moon = days ? lunar(day) : null
  const index = (month - 1) * 2 + (d >= 15 ? 1 : 0)
  const term = days?.[index] === d ? terms[index] : ''
  const events = [moon?.festival, fixed[day.slice(5)]]
  if (date(day).getUTCDay() === 0) {
    if (month === 5 && d >= 8 && d <= 14) events.push('母亲节')
    if (month === 6 && d >= 15 && d <= 21) events.push('父亲节')
  }
  if (term) events.push(term === '清明' ? '清明节' : term)
  return { moon, events: events.filter(Boolean), schedule: holiday(day) }
}

export function yearProgress(day) {
  const year = +day.slice(0, 4)
  const start = year + '-01-01'
  const ordinal = diff(day, start) + 1
  const length = diff(year + 1 + '-01-01', start)
  return { ordinal, length, percent: Math.floor((100 * ordinal) / length) }
}

// 只按公历日期组合轻松的寄语，不读取个人资料或记录。
const readings = [
  ['灵感', '随手记下一个点子，给它留点生长的时间。', '速写', '急着定稿'],
  ['相逢', '一句简单的问候，或许会带来一段有趣的对话。', '约老友', '看手机走神'],
  ['从容', '给日程留一格空白，看看会有什么惊喜。', '散步', '排满日程'],
  ['专注', '关掉一会儿提示音，享受做完一件事的轻松。', '读书', '一心多用'],
  ['焕新', '挪一挪桌上的小摆件，换个角度看熟悉的风景。', '整理', '囤积杂物'],
  ['探索', '走一条没走过的小路，收集沿途的新鲜事。', '拍照', '匆匆赶路'],
  ['自在', '放一首喜欢的歌，跟着自己的节奏来。', '听歌', '盲目比较'],
  ['温暖', '把一句藏在心里的感谢，认真说给对方听。', '写信', '敷衍回复'],
  ['收获', '翻翻过去的笔记，你会发现许多悄悄发生的进步。', '回顾', '苛求完美'],
  ['勇气', '从最简单的一步开始，试试那件一直好奇的事。', '学新招', '反复犹豫'],
  ['松弛', '找个靠窗的位置，留几分钟看看云。', '晒太阳', '反复刷屏'],
]
const colors = [
  ['松石绿', '#318878'],
  ['琥珀黄', '#d49b32'],
  ['雾霾蓝', '#658cb4'],
  ['丁香紫', '#9377b9'],
  ['珊瑚橙', '#e97e65'],
  ['蔷薇粉', '#d87b9b'],
  ['竹青', '#7b9f65'],
]
export function fortune(day) {
  const seed = diff(day, '1970-01-01') >>> 0
  const pick = (n, size) => Math.floor(((Math.imul(seed, n) >>> 0) / 4294967296) * size)
  const [theme, message, good, avoid] = readings[pick(1640531535, readings.length)]
  const [color, hex] = colors[pick(2314234371, colors.length)]
  return { theme, message, good, avoid, color, hex, number: 1 + ((Math.imul(seed, 1093133) >>> 0) % 99) }
}
