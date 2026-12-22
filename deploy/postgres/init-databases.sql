SELECT format('CREATE ROLE zhiji LOGIN PASSWORD %L', :'zhiji_password')
WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'zhiji') \gexec
SELECT format('CREATE ROLE sepiida LOGIN PASSWORD %L', :'sepiida_password')
WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'sepiida') \gexec

SELECT 'CREATE DATABASE zhiji OWNER zhiji'
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'zhiji') \gexec
SELECT 'CREATE DATABASE sepiida OWNER sepiida'
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'sepiida') \gexec
