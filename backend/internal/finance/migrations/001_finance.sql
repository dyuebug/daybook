CREATE TABLE finance_books(id INTEGER PRIMARY KEY,name TEXT NOT NULL,currency TEXT NOT NULL CHECK(currency='CNY'),settings TEXT NOT NULL,created INTEGER DEFAULT(unixepoch()),updated INTEGER DEFAULT(unixepoch()));
CREATE TABLE finance_accounts(id INTEGER PRIMARY KEY AUTOINCREMENT,book INTEGER NOT NULL DEFAULT 1 REFERENCES finance_books,name TEXT NOT NULL,opening INTEGER NOT NULL,credit INTEGER NOT NULL,info TEXT NOT NULL,created INTEGER DEFAULT(unixepoch()),updated INTEGER DEFAULT(unixepoch()),UNIQUE(book,name));
CREATE TABLE finance_categories(id INTEGER PRIMARY KEY AUTOINCREMENT,book INTEGER NOT NULL DEFAULT 1 REFERENCES finance_books,parent INTEGER REFERENCES finance_categories,direction TEXT NOT NULL,name TEXT NOT NULL,info TEXT NOT NULL,created INTEGER DEFAULT(unixepoch()),updated INTEGER DEFAULT(unixepoch()));
CREATE UNIQUE INDEX finance_cat ON finance_categories(book,direction,ifnull(parent,0),name);
CREATE TABLE finance_rules(id INTEGER PRIMARY KEY AUTOINCREMENT,book INTEGER NOT NULL DEFAULT 1 REFERENCES finance_books,keyword TEXT NOT NULL,direction TEXT NOT NULL,category INTEGER NOT NULL REFERENCES finance_categories,account INTEGER REFERENCES finance_accounts,priority INTEGER NOT NULL,enabled INTEGER NOT NULL,created INTEGER DEFAULT(unixepoch()),updated INTEGER DEFAULT(unixepoch()),UNIQUE(book,keyword,direction));
CREATE TABLE finance_import_batches(id INTEGER PRIMARY KEY AUTOINCREMENT,book INTEGER NOT NULL DEFAULT 1 REFERENCES finance_books,name TEXT NOT NULL,day TEXT NOT NULL,n INTEGER NOT NULL,undone INTEGER NOT NULL DEFAULT 0,request TEXT UNIQUE NOT NULL,created INTEGER DEFAULT(unixepoch()));
CREATE TABLE finance_transactions(
 id INTEGER PRIMARY KEY AUTOINCREMENT,book INTEGER NOT NULL DEFAULT 1 REFERENCES finance_books,
 kind TEXT NOT NULL,day TEXT NOT NULL,clock TEXT NOT NULL,amount INTEGER NOT NULL CHECK(amount>0 AND amount<=100000000000),fee INTEGER NOT NULL,interest INTEGER NOT NULL,
 category INTEGER REFERENCES finance_categories,account INTEGER NOT NULL REFERENCES finance_accounts,destination INTEGER REFERENCES finance_accounts,
 original INTEGER REFERENCES finance_transactions,loan INTEGER REFERENCES finance_transactions,batch INTEGER REFERENCES finance_import_batches,
 stats INTEGER NOT NULL,budget INTEGER NOT NULL,info TEXT NOT NULL,source TEXT NOT NULL,request TEXT NOT NULL,
 version INTEGER NOT NULL DEFAULT 1,deleted INTEGER NOT NULL DEFAULT 0,created INTEGER DEFAULT(unixepoch()),updated INTEGER DEFAULT(unixepoch()),UNIQUE(book,source,request));
CREATE INDEX finance_day ON finance_transactions(book,deleted,day,clock,id);
CREATE INDEX finance_by_cat ON finance_transactions(category,day);
CREATE INDEX finance_refunds ON finance_transactions(original);
CREATE INDEX finance_repayments ON finance_transactions(loan);
CREATE TABLE finance_entries(tx INTEGER NOT NULL REFERENCES finance_transactions ON DELETE CASCADE,account INTEGER NOT NULL REFERENCES finance_accounts,delta INTEGER NOT NULL CHECK(delta!=0),PRIMARY KEY(tx,account));
CREATE INDEX finance_by_account ON finance_entries(account,tx);
CREATE TABLE finance_attachments(tx INTEGER PRIMARY KEY REFERENCES finance_transactions ON DELETE CASCADE,image TEXT NOT NULL);
CREATE TABLE finance_legacy_map(record INTEGER PRIMARY KEY,tx INTEGER UNIQUE NOT NULL REFERENCES finance_transactions,tag TEXT NOT NULL);
CREATE TABLE finance_budgets(id INTEGER PRIMARY KEY AUTOINCREMENT,book INTEGER NOT NULL DEFAULT 1 REFERENCES finance_books,category INTEGER REFERENCES finance_categories,amount INTEGER NOT NULL CHECK(amount>0),info TEXT NOT NULL,created INTEGER DEFAULT(unixepoch()),updated INTEGER DEFAULT(unixepoch()));
CREATE TABLE finance_templates(id INTEGER PRIMARY KEY AUTOINCREMENT,book INTEGER NOT NULL DEFAULT 1 REFERENCES finance_books,info TEXT NOT NULL,created INTEGER DEFAULT(unixepoch()),updated INTEGER DEFAULT(unixepoch()));
CREATE TABLE finance_schedules(id INTEGER PRIMARY KEY AUTOINCREMENT,book INTEGER NOT NULL DEFAULT 1 REFERENCES finance_books,info TEXT NOT NULL,created INTEGER DEFAULT(unixepoch()),updated INTEGER DEFAULT(unixepoch()));
CREATE TABLE finance_schedule_runs(schedule INTEGER NOT NULL REFERENCES finance_schedules ON DELETE CASCADE,day TEXT NOT NULL,status TEXT NOT NULL,tx INTEGER REFERENCES finance_transactions,PRIMARY KEY(schedule,day));
CREATE TABLE finance_migrations(version INTEGER PRIMARY KEY,created INTEGER DEFAULT(unixepoch()));
INSERT INTO finance_migrations(version) VALUES(1);
