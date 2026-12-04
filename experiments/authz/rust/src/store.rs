use std::env;
use std::fs;

use anyhow::Result;
use chrono::{DateTime, Utc};
use serde::Serialize;
use sqlx::postgres::{PgPool, PgRow};
use sqlx::{FromRow, query, query_as, query_scalar, raw_sql};

#[derive(Clone, Debug, FromRow, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Person {
    pub id: String,
    pub company_id: String,
    pub role: String,
}

#[derive(Clone, Debug, FromRow)]
pub struct Team {
    pub id: String,
    pub company_id: String,
}

#[derive(Clone, Debug, FromRow)]
pub struct TeamMember {
    pub team_id: String,
    pub person_id: String,
}

#[derive(Clone, Debug, FromRow, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Folder {
    pub id: String,
    pub company_id: String,
    pub parent_id: Option<String>,
    pub owner_id: String,
}

#[derive(Clone, Debug, FromRow, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Doc {
    pub id: String,
    pub company_id: String,
    pub folder_id: String,
    pub author_id: String,
    pub title: String,
    pub status: String,
    pub locked: bool,
}

#[derive(Clone, Debug, FromRow, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Comment {
    pub id: String,
    pub doc_id: String,
    pub author_id: String,
    pub body: String,
}

#[derive(Clone, Debug, FromRow)]
pub struct Share {
    pub thing: String,
    pub who: String,
    pub role: String,
    pub expires_at: Option<DateTime<Utc>>,
}

#[derive(Clone, Debug, FromRow, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Role {
    pub id: String,
    pub company_id: String,
    pub actions: Vec<String>,
}

#[derive(Clone, Debug, FromRow)]
pub struct RoleMember {
    pub role_id: String,
    pub person_id: String,
}

pub enum Row {
    Person(Person),
    TeamMember(TeamMember),
    Folder(Folder),
    Doc(Doc),
    Comment(Comment),
    Share(Share),
    Role(Role),
    RoleMember(RoleMember),
}

/// What someone holds, for tools that don't store it. Teams, nesting and end dates are worked out
/// in SQL.
#[derive(Debug, FromRow, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Facts {
    pub id: String,
    pub company_id: String,
    pub role: String,
    /// Doc actions from roles the company made.
    pub actions: Vec<String>,
    /// This and the two after it are folders, with every folder inside them.
    pub owns: Vec<String>,
    pub edits_folders: Vec<String>,
    pub views_folders: Vec<String>,
    pub edits_docs: Vec<String>,
    pub views_docs: Vec<String>,
}

/// What someone was given, as the rows say it. Nesting is left to the tool, end dates are not.
pub struct Held {
    pub teams: Vec<String>,
    pub shares: Vec<Share>,
    pub owns: Vec<String>,
    pub roles: Vec<Role>,
}

#[derive(Clone)]
pub struct Store {
    pub db: PgPool,
}

impl Store {
    pub async fn open(tool: &str) -> Result<Self> {
        let server = env::var("POSTGRES").unwrap_or("postgres://postgres:postgres@127.0.0.1:55450".into());
        let name = format!("authz_rust_{tool}");
        let admin = PgPool::connect(&format!("{server}/postgres")).await?;
        let exists: bool = query_scalar("select exists (select from pg_database where datname = $1)")
            .bind(&name)
            .fetch_one(&admin)
            .await?;
        if !exists {
            raw_sql(&format!("create database {name}")).execute(&admin).await?;
        }
        Ok(Store { db: PgPool::connect(&format!("{server}/{name}")).await? })
    }

    pub async fn reset(&self) -> Result<()> {
        for name in ["schema", "seed"] {
            raw_sql(&fs::read_to_string(format!("../app/{name}.sql"))?).execute(&self.db).await?;
        }
        Ok(())
    }

    pub async fn person(&self, id: &str) -> Result<Option<Person>> {
        Ok(query_as("select * from people where id = $1").bind(id).fetch_optional(&self.db).await?)
    }

    pub async fn folder(&self, id: &str) -> Result<Option<Folder>> {
        Ok(query_as("select * from folders where id = $1").bind(id).fetch_optional(&self.db).await?)
    }

    pub async fn doc(&self, id: &str) -> Result<Option<Doc>> {
        Ok(query_as("select * from docs where id = $1").bind(id).fetch_optional(&self.db).await?)
    }

    /// The comment and the doc it's on.
    pub async fn comment(&self, id: &str) -> Result<Option<(Comment, Doc)>> {
        let comment: Option<Comment> =
            query_as("select * from comments where id = $1").bind(id).fetch_optional(&self.db).await?;
        let Some(comment) = comment else { return Ok(None) };
        Ok(self.doc(&comment.doc_id).await?.map(|doc| (comment, doc)))
    }

    /// Every row, for tools that keep their own copy.
    pub async fn everything(&self) -> Result<Vec<Row>> {
        let mut rows = vec![];
        self.add(&mut rows, "people", Row::Person).await?;
        self.add(&mut rows, "team_members", Row::TeamMember).await?;
        self.add(&mut rows, "folders", Row::Folder).await?;
        self.add(&mut rows, "docs", Row::Doc).await?;
        self.add(&mut rows, "comments", Row::Comment).await?;
        self.add(&mut rows, "shares", Row::Share).await?;
        self.add(&mut rows, "roles", Row::Role).await?;
        self.add(&mut rows, "role_members", Row::RoleMember).await?;
        Ok(rows)
    }

    async fn add<T>(&self, rows: &mut Vec<Row>, table: &str, row: fn(T) -> Row) -> Result<()>
    where
        T: for<'r> FromRow<'r, PgRow> + Send + Unpin,
    {
        let sql = format!("select * from {table}");
        rows.extend(query_as(&sql).fetch_all(&self.db).await?.into_iter().map(row));
        Ok(())
    }

    pub async fn facts(&self, id: &str) -> Result<Option<Facts>> {
        let sql = "
            with recursive held as (
                select thing, role from shares
                where (who = 'person:' || $1
                        or who in (select 'team:' || team_id from team_members where person_id = $1))
                    and (expires_at is null or expires_at > now())
            ), tree as (
                select id, 'owner' as role from folders where owner_id = $1
                union
                select substr(thing, 8), role from held where thing like 'folder:%'
                union
                select folders.id, tree.role from folders join tree on folders.parent_id = tree.id
            )
            select people.*,
                array(
                    select distinct action from role_members join roles on roles.id = role_id, unnest(actions) as action
                    where person_id = $1
                ) as actions,
                array(select id from tree where role = 'owner') as owns,
                array(select id from tree where role = 'editor') as edits_folders,
                array(select id from tree where role = 'viewer') as views_folders,
                array(select substr(thing, 5) from held where thing like 'doc:%' and role = 'editor') as edits_docs,
                array(select substr(thing, 5) from held where thing like 'doc:%' and role = 'viewer') as views_docs
            from people where id = $1";
        Ok(query_as(sql).bind(id).fetch_optional(&self.db).await?)
    }

    pub async fn held(&self, id: &str) -> Result<Held> {
        let shares = "
            select * from shares
            where (who = 'person:' || $1
                    or who in (select 'team:' || team_id from team_members where person_id = $1))
                and (expires_at is null or expires_at > now())";
        let roles = "select roles.* from roles join role_members on role_id = roles.id where person_id = $1";
        Ok(Held {
            teams: query_scalar("select team_id from team_members where person_id = $1")
                .bind(id)
                .fetch_all(&self.db)
                .await?,
            shares: query_as(shares).bind(id).fetch_all(&self.db).await?,
            owns: query_scalar("select id from folders where owner_id = $1").bind(id).fetch_all(&self.db).await?,
            roles: query_as(roles).bind(id).fetch_all(&self.db).await?,
        })
    }

    pub async fn folders_in(&self, company: &str) -> Result<Vec<Folder>> {
        Ok(query_as("select * from folders where company_id = $1").bind(company).fetch_all(&self.db).await?)
    }

    /// Everyone in the doc's company, for tools that can't work out who can see it.
    pub async fn colleagues(&self, doc: &str) -> Result<Vec<String>> {
        let sql = "select people.id from people join docs on docs.company_id = people.company_id where docs.id = $1";
        Ok(query_scalar(sql).bind(doc).fetch_all(&self.db).await?)
    }

    /// Every doc in the person's company, for tools that can't work out which they see.
    pub async fn company_docs(&self, person: &str) -> Result<Vec<Doc>> {
        let sql = "select docs.* from docs join people on docs.company_id = people.company_id where people.id = $1";
        Ok(query_as(sql).bind(person).fetch_all(&self.db).await?)
    }

    /// 404 material: whether a row of this table is in this company.
    pub async fn in_company(&self, table: &str, id: &str, company: &str) -> Result<bool> {
        let sql = format!("select exists (select from {table} where id = $1 and company_id = $2)");
        Ok(query_scalar(&sql).bind(id).bind(company).fetch_one(&self.db).await?)
    }

    pub async fn run(&self, sql: &str, values: &[&str]) -> Result<()> {
        let mut statement = query(sql);
        for value in values {
            statement = statement.bind(*value);
        }
        statement.execute(&self.db).await?;
        Ok(())
    }
}

/// A file from the folder every language shares.
pub fn policy(name: &str) -> Result<String> {
    Ok(fs::read_to_string(format!("../policies/{name}"))?)
}
