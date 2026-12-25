# 个人记账

## 初次使用

打开「个人记账」，从「账户」核对现金、微信零钱、支付宝和银行卡的期初日期、余额。信用卡的期初欠款填正数，账面欠款显示负数。可在「更多 → 记账设置」分别指定默认收入账户、支出账户、账期、周起始日、账本时区及预算提醒。仅使用人民币，金额精确到分。显示精度不改变账面金额。

旧版有收支时，在电脑端点击「备份并迁移旧账」并确认。系统先在事务内预演并回滚，在原数据库旁生成带时间戳的 `.before-finance-*.bak` 整库副本，再迁移并逐条核对。预演、备份或迁移失败将保留原始数据。原记录保留，旧账进入「历史未分配」，计入当期收支，默认不计入资产。迁移前旧收支只读。将历史交易改到实际账户前，请核对该账户的期初余额，避免重复计算。

## AI 记账

点击「AI 记账」，输入一至八笔人民币收支，用逗号、分号、句号或换行分隔。写明金额单位时，也可以用「然后」「接着」连接多笔。点「生成预览」后可逐条展开编辑或删除，最后点击「确认入账」。关闭弹窗不会写入交易。点「手动记账」可随时改用普通表单。

> 昨天早上微信买早餐12元，中午支付宝吃饭25元，晚上打车花了30元，今天银行卡收到工资8000元。

前三笔沿用昨天，第四笔切换到今天。未写日期时从账本当天开始。上周五指上一自然周的星期五。支持 08:12、下午3点半、晚上八点半等时刻，只写早上、中午、晚上时分别建议 08:00、12:00、20:00。未写时间则使用账本当前时间。推断的字段会在每行标注，未写账户时使用匹配的个人规则或收支默认账户。

例如「上周五下午3点半微信在星巴克买咖啡18元，备注加冰 #工作日 #通勤」。可在金额后写「商家 星巴克 备注 加冰 标签 工作日 通勤」。末尾与现有分类同名的 #关键词沿用指定分类的写法，可用「标签」明确指定同名标签。

本机默认仅用本地规则。配置助手模型并在记账设置主动授权后，电脑版「AI 记账」会向该模型发送本次输入，聊天助手仅在本地难以判断时调用。不会附带账户清单、余额、交易历史或聊天历史。配对设备的「AI 记账」仅本地解析。模型异常时可改用本机识别或手动记账。

## 财务助手

在「个人记账 → 财务助手」输入问题，或选择常用问题、修改日期和账户后点「查询」。结果显示实际起止日期、统计口径和数据不足提示。点击带箭头的卡片、图表条或表格的「明细」，可以核对组成这项统计的账单。隐私模式会隐藏输入区和结果。

| 想了解的内容 | 可以这样问 | 计算方式 |
| --- | --- | --- |
| 指定时间收支 | 2025-01-01 至 2025-03-31 的收支 | 按统计设置汇总，退款按发生日冲减支出，转账只计手续费，借贷只计利息 |
| 分类消费 | 近30天餐饮花了多少？本月钱都花在哪了？（分两次问） | 指定分类含子分类，按分类查看时按一级分类净支出降序排列 |
| 账户余额和流水 | 微信零钱余额和本月流水 | 显示期末余额和实际流入流出，包含转账本金等。预览最近 20 笔，点击卡片查看全部 |
| 月报与年报 | 上个月的财务总结、今年的财务总结 | 结余等于收入减净支出。图表按有记录的日或月展示 |
| 同比和环比 | 本月收支同比和环比 | 参考期分别为去年同期和上一期。未结束的账期按同期比较。基数为零或负数时不计算变化率 |
| 固定支出 | 有哪些固定支出？ | 默认最近三个完整账期。只统计已纳入收支统计的周期支出及订阅已关联的支出，占比以退款前总支出为分母 |
| 消费异常 | 本月有异常消费吗？ | 查询起始日前 90 天内，同一分类至少有 5 笔可比较消费才分析。单笔超过历史中位数的 3 倍时提示核对 |
| 储蓄目标 | 应急金还差多少？或今年储蓄目标3万元，完成了多少？ | 已保存的目标按实际分配查询。直接提供目标金额时，按期间结余临时测算，负结余时进度为零，缺口计入赤字 |
| 预算执行 | 本月餐饮预算执行情况 | 使用与查询时间重叠的预算，按每份预算的完整周期计算已用、剩余和执行率。总预算和分类预算分别展示 |
| 支出预测 | 预测下个月的支出 | 下个账期的**估算**取最近三个已结束账期的净支出平均值，四舍五入到分。每期都要有正向支出，均值须为正。未考虑季节变化 |

日期以账本时区为准。支持今天、昨天、上周五、近 30 天、上月、上季度、今年和明确的年月日区间，最多查询五年。本月和上月遵循记账设置的账期起始日，指定年月按自然月。一般查询默认本账期截至今天，临时储蓄测算默认今年至今。每次可指定一个账户和一个分类，重名分类可写完整路径，如「餐饮/早餐」。

**隐私和模型授权**　查询独立于聊天和记账确认，不保存问题或修改账本。金额由程序从本地账本计算。电脑端需先配置助手模型并在记账设置中授权，再逐次勾选「本次允许使用已配置的模型」。配对设备仅使用本地查询。模型只接收固定词表内的问题关键词、时间范围类型、是否指定账户和分类，以及报表类型、汇总结论标记和候选解读句。不会附带原文、日期、名称、目标金额、余额、交易明细或聊天记录。模型只能选择预定义报表和经过核对的解释句。模型不可用或输出无效时，仍可使用本地查询。

## 订阅与固定开销

从「个人记账 → 订阅 → 新建订阅」填写名称、金额、付款账户、费用分类和备注，选择月付、季付、半年付、年付，或自定义每隔 1 至 12 个月、季度或年。开始日期表示服务从哪天生效，下次扣费日期决定首次处理哪一期。月末扣款遇到短月会提前至最后一天，之后恢复原日号。

- **商家会自动续费** 记录商家的续费安排。关闭后只在到期前提醒，到期后标记为已到期，不生成支出。请自行到商家处管理真实续费。
- **账本处理方式** 默认为仅提醒。到期后在「待确认付款」选择核对付款、关联已有支出或跳过。选择自动记账时，到期后由原周期任务生成账单。过去的扣费日期也会触发补记，请先核对日期。账本不会向银行发起扣款，也无法验证商家是否扣款成功。
- **提前提醒** 可设为 0 至 365 天，0 表示当天。在账本概览和订阅页查看。后端关闭时不能即时执行。订阅与普通周期共用调度器和执行记录，已有同笔普通周期任务时，请先暂停原任务。
- **暂停和取消** 会停止后续执行，保留历史账单和待核对付款。恢复时须选择今天或以后的日期，跳过已暂停的时间。调价、改名或换账户不改变原有待确认付款。

### 如何看金额

有效订阅包括已开始且仍有效的到期不续费项目。月均成本按每期金额除以周期月数，年均成本按月均乘 12，汇总后再四舍五入到分。分类占比按月均成本计算。例如季付 90 元和年付 600 元合计月均 80 元、年均 960 元。

固定开销按账本时区的自然月、自然年显示。计划金额按应付日汇总已处理的付款、待确认和后续续费计划，未续费到期、跳过或关联账单已删除的期次不计入。「本月即将扣费」只统计从今天到月底尚未入账的计划。「已入账」按有效关联支出的实际账单日期和金额汇总，包括自动记账。预计金额本身不会改变收支、预算或余额。

### 导入和核对付款

系统按同一账户、应付日及前后各一天核对支出。已导入的唯一同名或同商户、同金额支出可直接关联，保留原始账单来源和导入批次。自动记账遇到相似、金额不符或多个候选时会转待确认。可在核对付款时选择已有支出或填写账单编号，确实是另一笔才勾选另记。

先自动记账再导入时，存在相似已入账付款的行默认跳过。预览中可逐行确认是另一笔支出，提交时会再次查重。原有完全相同的重复行仍会跳过。先有待确认付款时，导入可关联唯一明确匹配的期次。撤销导入或删除已关联账单会移除相应的已入账金额，保留执行历史，不会自动再生成一次。跨多日、跨账户或商家名称与金额同时变化时，请人工核对。

订阅复用现有的周期计划表和执行记录表，随账本 ZIP 一起备份。查询使用 `GET /api/finance/subscriptions`，保存使用 `POST /api/finance/subscriptions/save`，确认或跳过使用 `POST /api/finance/subscriptions/resolve`。保存已有订阅须带上最新版本号，付款处理按订阅编号和应付日去重。

## 储蓄目标

从「个人记账 → 储蓄 → 新建目标」填写名称、图标、目标金额、开始日、完成日期和备注。可关联固定的资产账户，也可以每次存入时单独选择资金所在账户。初始已存金额从创建当天已有余额分配，开始日设在未来时请先留空。若实际存款尚未记到账本，请先在「账户」核对期初余额或补录真实流水。

- **存入** 把账户中的一部分余额留给目标。假设账户有 1,000 元，分配给旅行 600 元后，其他目标最多再分 400 元。账户余额仍为 1,000 元。
- **取出** 解除该目标在所选账户的分配，资金仍在原账户。要花这笔钱，请先取出，再正常记支出。
- **账户转入** 从另一个资产账户转到目标关联账户并分配，生成一笔内部转账，不计收支和预算。两账户的「计入总资产」设置需相同。这里只记录账本变动，不发起银行支付。关联转账保留历史，需转回时先取出，再另记转账。
- **暂停或归档** 保留已存和历史，可取出或恢复。更换关联账户前请先取出已存资金。手动存取和跨账户转账都按日期检查可用余额，补记、修改或撤销旧账也会检查。

进度按实际已存除以目标金额计算，最高显示 100%。达标后页面即时提示，记账概览也会提醒。取出后若低于目标，完成状态自动更新。打开「储蓄历史」可查看各笔变动和余额折线图。

剩余天数为今天到截止日的日期差。需存金额用缺口除以从今天或未来开始日到截止日的天数或所跨自然月数，含首尾，向上取整到分。今天到期仍可存入，逾期后不再计算每日和每月要求。预计完成日期用缺口除以从开始日至今天的日均净存入，向上取整到天。初始已存不计入速度，净新增不为正或未满一天时不估算。

财务助手可问「我的储蓄目标进度如何？」或「旅行基金还差多少？」。查询已保存目标只在本机处理，显示当前快照。问「今年储蓄目标3万元，完成了多少？」会按期间收支结余临时试算，不更改已保存目标。

新版启动时在原账本上新增目标和流水表。升级前请另存完整备份，旧版程序无法打开升级后的账本。新版 ZIP 包含全部目标和存取记录。恢复旧版 ZIP 会用旧账替换整个账本，其中没有储蓄目标。

## 记账与核对

- 直接向网页 Agent 或已绑定的微信、QQ 私聊发送“微信午饭25元”。单笔和多笔都先预览，回复「确认记账」后才入账。可在「更多 → 自动分类」设置关键词、账户、分类和优先级。参见[消息示例与纠错](assistant.md#记账与查账)。
- 在账本页按 N 或点击记账按钮，金额框支持加减乘除。可添加标签、商家和一张 2 MB 内的 PNG、JPEG 或 WebP，按需关闭预算或统计。记账模板可在保存前修改。
- 信用卡还款选从银行卡到信用卡的转账。转账只计手续费，借贷只计利息，本金不计收支。借贷管理按剩余本金统计应收、应付。已由借贷管理记录的本金请勿再建同额债权或债务账户。
- 退款关联原支出，按实际退款日冲减支出和预算，继承原分类和统计开关。信用消费退回原信用账户。原单与相关交易可一起批量移入回收站或恢复。校准会产生独立调整记录，不计收支。
- 纳入资产的账户以期初和有效流水计算，正余额计入资产，透支计入负债，再计入未结清的应收和应付。概览按标明的截止日显示资产。统计范围较长时趋势图最多分 31 组，热力图显示末尾 366 天。固定支出包含周期任务生成的支出和订阅已关联的付款，同一笔只计一次。

## 周期和提醒

普通周期任务可选择自动记账或仅提醒。后端启动时检查到期任务，运行期间每 20 秒检查一次，每轮每个任务最多补 100 期。月末遇到短月取最后一天，后续按原始日号恢复。暂停期间保留计划，恢复后补记未执行的日期。若不希望补记，请先调整起始日期。已执行的日期不会因删除账单而自动重新生成。

提醒显示在账本内。后端关闭期间不能即时执行或提醒，重新运行后可查看执行历史。若任务持续待执行，请检查账户、分类和待还本金。预算默认在使用率达到 80% 时提醒，可逐项调整阈值。

## 数据管理与隐私

导入、导出、备份、恢复、旧账迁移和修改财务设置仅限运行后端的电脑。已配对设备共用此个人账本，可查账和记账。金额隐藏用于防止旁观，编辑和导出的原始金额仍可读取。财务模型默认关闭，使用第三方聊天渠道时消息会经过该平台。

1. 从「更多 → 数据管理」下载模板，选择 CSV 或 XLSX，核对字段映射、账户、分类和重复项，确认后仅写入有效且未重复的行。支持整批撤销，已有后续关联的账单需先处理关联。
2. 单文件不超过 8 MB、10,000 条和 100 列。Excel 读取首张工作表，请将公式转成值。导入支持收支、转账、借入和借出。暂未适配专用微信、支付宝对账单格式。
3. 账单页可导出筛选结果。表格用于核对和交换数据，带关联的退款、还款、附件及设置等请使用完整 ZIP 备份。备份限 64 MB，展开后不超过 256 MB，含财务数据和图片，不含其他日序模块及助手聊天。文件未加密，请妥善保管。
4. 恢复前请另存当前账本。确认后替换整个个人账本，校验失败会回滚，恢复成功后财务模型权限默认关闭。请核对周期任务和默认账户。

## 接口约定

GET `savings` 返回目标列表 `goals` 和各账户的可用及已分配金额 `funds`。GET `savings/history?id=目标ID` 按日期和记录顺序返回存取流水。POST `savings/save` 传 `{id,version,name,target,start,due,accountId,icon,note,status,initial,initialAccountId,requestId}`；创建时省略 id、version，status 可选 active、paused、archived。POST `savings/move` 传 `{id,version,kind,amount,date,accountId,fromAccountId,note,requestId}`，kind 为 deposit、withdraw 或 transfer。成功后返回最新目标，后续修改需带最新 version 和新的 requestId。

POST `advisor` 接收 `{question,useModel}`，返回 `{kind,title,from,to,summary,basis,notice,estimated,metrics,chart,columns,moneyColumns,rows,method,explanation,modelNotice}`。问题最多 300 字，`useModel` 默认关闭。结果中的 `filter` 对应账单明细参数。`flow` 支持统计收入 income、净支出 expense、账户流入 inflow 和账户流出 outflow。`id` 或 `ids` 可定位交易，单组最多 100 个正整数 ID。

POST parse 接收 {text}，返回 {items:[{transaction,inferred,source}],method,notice}。POST confirm 接收 {confirm:true,requestId,items}，仅接收确认后的收支列表，以同一个请求编号重试可避免重复写入。任一行未通过业务校验则整批回滚。

共用 /api/finance/ 前缀、shared/api.js 和原有鉴权。字段一律 lowerCamelCase，ID 为数字，金额为十进制元字符串，日期 YYYY-MM-DD，时间 HH:mm。模型授权默认关闭。设置中的第一个默认账户初始化为现金，可修改。

GET state 返回下列 State，各集合均数组，归档也保留。GET transactions?from&to&type&scope&accountId&categoryId&tag&merchant&min&max&q&deleted=1&offset&limit 返回 {items:Transaction[],total:number,days:[{date,income,expense}]}，scope 可选 stats 或 budget，日期含两端，默认50条，最多500。GET transaction?id 返回 Transaction。GET report?from&to 返回 {items:Transaction[],accounts:Account[],opening:Account[],assets,liabilities,net}，accounts 为截止日末余额，opening 为开始前一日，items 全区间含转账等全部有效流水，供统计和资产趋势使用（按 entries 重建趋势，注意账户 openingDate 和 openingBalance）。GET state 中 accounts 为当前余额。

字段列表中 bool 标 b，数值标 n，其他默认字符串。
- State {today,clock,accounts,categories,rules,settings,budgets,templates,schedules,runs,batches,loans,alerts:string[]}
- Account {id:n,name,kind(cash/bank/wechat/alipay/saving/investment/other/credit/huabei/baitiao/loan/liability/history),nature(asset/liability),openingBalance,openingDate,balance,includeInAssets:b,archived:b,icon,color,sortOrder:n,note,creditLimit,billingDay:n,repaymentDay:n}。负债期初输入正数欠款，balance 返回有符号余额(欠款为负)，调整目标输入有符号余额。默认账户看 settings。history 为旧账专用。
- Category {id:n,parentId:n,direction(expense/income),name,icon,color,sortOrder:n,enabled:b}
- Rule {id:n,keyword,direction,categoryId:n,accountId:n,priority:n,enabled:b}
- Settings {defaultAccountId:n,incomeAccountId:n,defaultType,precision:n,monthStart:n,weekStart:n(1-7),privacy:b,incomeColor,expenseColor,allowModel:b,reminders:b,budgetAlerts:b,timezone(IANA 或 Local)}
- Transaction {id:n,version:n,requestId,type(expense/income/transfer/refund/borrow/lend/repay/collect/adjustment),amount,accountId:n,toAccountId:n,categoryId:n,date,time,title,merchant,note,tags:string[],includeInStats:b,includeInBudget:b,originalTransactionId:n,loanId:n,party,dueDate,fee,interest,source,deleted:b,entries:[{accountId:n,delta}],attachment(图片dataURL,仅详情返回),hasAttachment:b,ruleKeyword}。fee 转账手续费和 interest 还款/收回利息跟在主记录，不另显示一行。统计请将 fee / repay.interest 计支出，collect.interest 计收入。refund 继承原分类及开关，冲减支出和预算。adjustment 仅通过校准创建，entries 取实际方向。传回完整交易对象允许，只读字段由后端覆盖，编辑时 hasAttachment=false 清除原图。ruleKeyword 非空时同步保存个人规则。
- Loan {id:n(借入借出交易ID),type(borrow/lend),party,date,dueDate,amount,paid,remaining,accountId:n,note} 应收应付单独计入 report 资产和负债，不重复列入 accounts
- Budget {id:n,name,kind(month/year/category/custom),categoryId:n,from,to,amount,threshold:n,used}
- Template {id:n,name,transaction:Transaction}
- Schedule {id:n,name,transaction:Transaction,unit(day/week/month/quarter/year),interval:n,start,end,time,mode(auto/remind),paused:b,next}
- Run {scheduleId:n,date,status,transactionId:n}
- Batch {id:n,name,date,count:n,undone:b}

POST save 传 Transaction 返回 Transaction，创建必填 requestId，编辑需 id/version；POST delete 或 restore 传 {id,version}；POST batch {action:delete/category/restore,items:[{id,version}],categoryId}。POST account/save 传 Account（含归档），account/adjust {accountId,amount,date,note,requestId}，category/save 传 Category，category/merge {id,targetId}。POST rule/save、budget/save、template/save、schedule/save、settings 传相应对象，删除 rule/delete 等传 {id}。完成后刷新 state。旧接口 /api/list 返回的财务记录 使用独立正数编号段，通过 financeId 打开流水详情。
本机数据管理：GET export?同transactions筛选&format=csv 或 xlsx、GET backup 使用 shared/api.js 带配对的请求获取文件；POST restore-backup {data:ZIP 文件的 base64,confirm:true}。POST import/preview {name,data:文件base64不含前缀,mapping:{字段名:原列名}} 返回 {headers:string[],mapping,rows:[{transaction:Transaction,error,duplicate:b}]}，字段名 date,time,type,amount,account,toAccount,category,title,note,merchant,tags,fee,party,dueDate,stats,budget；POST import/commit 传同样对象加 requestId，自动跳过错误/重复行，返回 {count,skipped}；POST import/undo {id}。备份仅含个人记账完整数据；附件随备份。
