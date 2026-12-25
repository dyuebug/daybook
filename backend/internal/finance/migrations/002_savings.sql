CREATE TABLE finance_goals(
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 name TEXT NOT NULL UNIQUE, target INTEGER NOT NULL CHECK(target BETWEEN 1 AND 100000000000),
 start TEXT NOT NULL, due TEXT NOT NULL CHECK(start<=due),
 account INTEGER REFERENCES finance_accounts, icon TEXT NOT NULL, note TEXT NOT NULL,
 status TEXT NOT NULL CHECK(status IN ('active','paused','archived')),
 version INTEGER NOT NULL DEFAULT 1 CHECK(version>0), request TEXT NOT NULL UNIQUE
);
CREATE TABLE finance_savings(
 id INTEGER PRIMARY KEY AUTOINCREMENT, goal INTEGER NOT NULL REFERENCES finance_goals,
 account INTEGER NOT NULL REFERENCES finance_accounts, day TEXT NOT NULL,
 kind TEXT NOT NULL CHECK(kind IN ('initial','deposit','withdraw','transfer')),
 delta INTEGER NOT NULL CHECK(abs(delta) BETWEEN 1 AND 100000000000 AND (delta<0)=(kind='withdraw')),
 tx INTEGER UNIQUE REFERENCES finance_transactions, note TEXT NOT NULL, request TEXT NOT NULL UNIQUE,
 CHECK((tx IS NOT NULL)=(kind='transfer'))
);
CREATE INDEX finance_savings_goal ON finance_savings(goal,day,id);
CREATE INDEX finance_savings_account ON finance_savings(account,day);
CREATE UNIQUE INDEX finance_savings_initial ON finance_savings(goal) WHERE kind='initial';
INSERT INTO finance_migrations(version) VALUES(2);
