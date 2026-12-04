mod authz;
mod store;
mod tools;

use std::env;
use std::sync::Arc;

use anyhow::{Result, bail};
use axum::extract::{FromRequestParts, Path, State};
use axum::http::StatusCode;
use axum::http::request::Parts;
use axum::response::{IntoResponse, Response};
use axum::routing::{delete, get, post};
use axum::{Json, Router};
use chrono::{DateTime, Utc};
use serde::Deserialize;
use serde_json::{Value, json};
use sqlx::{query_as, query_scalar};

use authz::{Authz, DOC_ACTIONS, Kind, Thing, Who};
use store::{Comment, Doc, Person, Role, RoleMember, Row, Share, Store, Team, TeamMember};

struct Docs {
    authz: Box<dyn Authz>,
    store: Store,
}

type App = State<Arc<Docs>>;
type Answer = Result<Json<Value>, Refused>;

pub enum Refused {
    Status(StatusCode),
    Failed(anyhow::Error),
}

const NOT_FOUND: Refused = Refused::Status(StatusCode::NOT_FOUND);
const FORBIDDEN: Refused = Refused::Status(StatusCode::FORBIDDEN);

impl<E: Into<anyhow::Error>> From<E> for Refused {
    fn from(error: E) -> Self {
        Refused::Failed(error.into())
    }
}

impl IntoResponse for Refused {
    fn into_response(self) -> Response {
        let (status, error) = match self {
            Refused::Status(status) => (status, status.to_string()),
            Refused::Failed(error) => {
                eprintln!("{error:?}");
                (StatusCode::INTERNAL_SERVER_ERROR, error.to_string())
            }
        };
        (status, Json(json!({ "error": error }))).into_response()
    }
}

/// Signing in isn't what this is about: the caller says who they are.
impl<S: Send + Sync> FromRequestParts<S> for Who {
    type Rejection = Refused;

    async fn from_request_parts(parts: &mut Parts, _: &S) -> Result<Self, Refused> {
        let header = |name| parts.headers.get(name).and_then(|value| value.to_str().ok());
        Ok(Who {
            id: header("x-user").unwrap_or_default().into(),
            only: header("x-only").map(|only| only.split(',').map(String::from).collect()),
        })
    }
}

impl Docs {
    /// 404 when they can't see it at all, 403 when they can but can't do this.
    async fn must(&self, who: &Who, action: &str, thing: &Thing, seen: &Thing) -> Result<(), Refused> {
        if self.authz.can(who, action, thing).await? {
            return Ok(());
        }
        Err(if self.authz.can(who, "view", seen).await? { FORBIDDEN } else { NOT_FOUND })
    }

    async fn must_manage(&self, who: &Who, company: &str) -> Result<(), Refused> {
        if self.authz.can(who, "manage", &Thing::new(Kind::Company, company)).await? {
            return Ok(());
        }
        let me = self.store.person(&who.id).await?;
        Err(if me.is_some_and(|me| me.company_id == company) { FORBIDDEN } else { NOT_FOUND })
    }

    /// The doc, when they may do the action to it.
    async fn doc(&self, who: &Who, action: &str, id: &str) -> Result<Doc, Refused> {
        let doc = self.store.doc(id).await?.ok_or(NOT_FOUND)?;
        let thing = Thing::doc(id);
        self.must(who, action, &thing, &thing).await?;
        Ok(doc)
    }

    async fn added(&self, row: Row) -> Result<()> {
        self.authz.changed(None, Some(&row)).await
    }

    async fn removed(&self, row: Row) -> Result<()> {
        self.authz.changed(Some(&row), None).await
    }

    async fn updated(&self, before: Doc, after: Doc) -> Answer {
        let answer = Json(json!(after));
        self.authz.changed(Some(&Row::Doc(before)), Some(&Row::Doc(after))).await?;
        Ok(answer)
    }
}

async fn reset(app: App) -> Answer {
    app.store.reset().await?;
    app.authz.start().await?;
    Ok(Json(json!({})))
}

async fn list_docs(app: App, who: Who) -> Answer {
    let ids = app.authz.docs(&who).await?;
    let docs: Vec<Doc> =
        query_as("select * from docs where id = any ($1) order by id").bind(ids).fetch_all(&app.store.db).await?;
    Ok(Json(json!(docs)))
}

#[derive(Deserialize)]
struct NewDoc {
    id: String,
    folder: String,
    title: String,
}

async fn add_doc(app: App, who: Who, Json(new): Json<NewDoc>) -> Answer {
    let folder = app.store.folder(&new.folder).await?.ok_or(NOT_FOUND)?;
    let thing = Thing::new(Kind::Folder, &folder.id);
    app.must(&who, "add", &thing, &thing).await?;
    let sql = "insert into docs (id, title, folder_id, company_id, author_id) values ($1, $2, $3, $4, $5) returning *";
    let doc: Doc = query_as(sql)
        .bind(new.id)
        .bind(new.title)
        .bind(folder.id)
        .bind(folder.company_id)
        .bind(who.id)
        .fetch_one(&app.store.db)
        .await?;
    let answer = Json(json!(doc));
    app.added(Row::Doc(doc)).await?;
    Ok(answer)
}

async fn get_doc(app: App, who: Who, Path(id): Path<String>) -> Answer {
    let doc = app.doc(&who, "view", &id).await?;
    let allowed = app.authz.allowed(&who, &id).await?;
    let mut answer = json!(doc);
    answer["can"] = DOC_ACTIONS.into_iter().filter(|action| allowed.iter().any(|one| one == action)).collect();
    Ok(Json(answer))
}

#[derive(Deserialize)]
struct Edit {
    title: String,
}

async fn edit_doc(app: App, who: Who, Path(id): Path<String>, Json(edit): Json<Edit>) -> Answer {
    let before = app.doc(&who, "edit", &id).await?;
    let after = query_as("update docs set title = $2 where id = $1 returning *")
        .bind(id)
        .bind(edit.title)
        .fetch_one(&app.store.db)
        .await?;
    app.updated(before, after).await
}

async fn publish_doc(app: App, who: Who, Path(id): Path<String>) -> Answer {
    let before = app.doc(&who, "publish", &id).await?;
    let after = query_as("update docs set status = 'published' where id = $1 returning *")
        .bind(id)
        .fetch_one(&app.store.db)
        .await?;
    app.updated(before, after).await
}

#[derive(Deserialize)]
struct Lock {
    locked: bool,
}

async fn lock_doc(app: App, who: Who, Path(id): Path<String>, Json(lock): Json<Lock>) -> Answer {
    let before = app.doc(&who, "lock", &id).await?;
    let after = query_as("update docs set locked = $2 where id = $1 returning *")
        .bind(id)
        .bind(lock.locked)
        .fetch_one(&app.store.db)
        .await?;
    app.updated(before, after).await
}

async fn delete_doc(app: App, who: Who, Path(id): Path<String>) -> Answer {
    let doc = app.doc(&who, "delete", &id).await?;
    let db = &app.store.db;
    let comments: Vec<Comment> =
        query_as("delete from comments where doc_id = $1 returning *").bind(&id).fetch_all(db).await?;
    let shares: Vec<Share> =
        query_as("delete from shares where thing = 'doc:' || $1 returning *").bind(&id).fetch_all(db).await?;
    app.store.run("delete from docs where id = $1", &[&id]).await?;
    for comment in comments {
        app.removed(Row::Comment(comment)).await?;
    }
    for share in shares {
        app.removed(Row::Share(share)).await?;
    }
    app.removed(Row::Doc(doc)).await?;
    Ok(Json(json!({})))
}

async fn doc_people(app: App, who: Who, Path(id): Path<String>) -> Answer {
    app.doc(&who, "share", &id).await?;
    let mut people = app.authz.people(&id).await?;
    people.sort();
    Ok(Json(json!(people)))
}

impl Docs {
    /// The company the doc or folder is in, when they may share it.
    async fn shareable(&self, who: &Who, thing: &Thing) -> Result<String, Refused> {
        let sql = format!("select company_id from {}s where id = $1", thing.kind);
        let company: Option<String> = query_scalar(&sql).bind(&thing.id).fetch_optional(&self.store.db).await?;
        let company = company.ok_or(NOT_FOUND)?;
        self.must(who, "share", thing, thing).await?;
        Ok(company)
    }
}

#[derive(Deserialize)]
struct NewShare {
    who: String,
    role: String,
    until: Option<DateTime<Utc>>,
}

async fn share(app: App, who: Who, thing: Thing, new: NewShare) -> Answer {
    let company = app.shareable(&who, &thing).await?;
    let (table, id) = match new.who.split_once(':') {
        Some(("team", id)) => ("teams", id),
        Some(("person", id)) => ("people", id),
        _ => return Err(NOT_FOUND),
    };
    if !app.store.in_company(table, id, &company).await? {
        return Err(NOT_FOUND);
    }
    let thing = thing.to_string();
    let before: Option<Share> = query_as("select * from shares where thing = $1 and who = $2")
        .bind(&thing)
        .bind(&new.who)
        .fetch_optional(&app.store.db)
        .await?;
    let sql = "
        insert into shares (thing, who, role, expires_at) values ($1, $2, $3, $4)
        on conflict (thing, who) do update set role = excluded.role, expires_at = excluded.expires_at
        returning *";
    let after: Share =
        query_as(sql).bind(thing).bind(new.who).bind(new.role).bind(new.until).fetch_one(&app.store.db).await?;
    app.authz.changed(before.map(Row::Share).as_ref(), Some(&Row::Share(after))).await?;
    Ok(Json(json!({})))
}

async fn unshare(app: App, who: Who, thing: Thing, with: String) -> Answer {
    app.shareable(&who, &thing).await?;
    let gone: Option<Share> = query_as("delete from shares where thing = $1 and who = $2 returning *")
        .bind(thing.to_string())
        .bind(with)
        .fetch_optional(&app.store.db)
        .await?;
    app.removed(Row::Share(gone.ok_or(NOT_FOUND)?)).await?;
    Ok(Json(json!({})))
}

async fn share_doc(app: App, who: Who, Path(id): Path<String>, Json(new): Json<NewShare>) -> Answer {
    share(app, who, Thing::doc(&id), new).await
}

async fn share_folder(app: App, who: Who, Path(id): Path<String>, Json(new): Json<NewShare>) -> Answer {
    share(app, who, Thing::new(Kind::Folder, &id), new).await
}

async fn unshare_doc(app: App, who: Who, Path((id, with)): Path<(String, String)>) -> Answer {
    unshare(app, who, Thing::doc(&id), with).await
}

async fn unshare_folder(app: App, who: Who, Path((id, with)): Path<(String, String)>) -> Answer {
    unshare(app, who, Thing::new(Kind::Folder, &id), with).await
}

#[derive(Deserialize)]
struct NewComment {
    id: String,
    body: String,
}

async fn add_comment(app: App, who: Who, Path(doc): Path<String>, Json(new): Json<NewComment>) -> Answer {
    app.doc(&who, "view", &doc).await?;
    let comment: Comment =
        query_as("insert into comments (id, body, doc_id, author_id) values ($1, $2, $3, $4) returning *")
            .bind(new.id)
            .bind(new.body)
            .bind(doc)
            .bind(who.id)
            .fetch_one(&app.store.db)
            .await?;
    let answer = Json(json!(comment));
    app.added(Row::Comment(comment)).await?;
    Ok(answer)
}

async fn delete_comment(app: App, who: Who, Path(id): Path<String>) -> Answer {
    let (comment, doc) = app.store.comment(&id).await?.ok_or(NOT_FOUND)?;
    app.must(&who, "delete", &Thing::new(Kind::Comment, &id), &Thing::doc(&doc.id)).await?;
    app.store.run("delete from comments where id = $1", &[&id]).await?;
    app.removed(Row::Comment(comment)).await?;
    Ok(Json(json!({})))
}

#[derive(Deserialize)]
struct NewRole {
    id: String,
    actions: Vec<String>,
}

async fn add_role(app: App, who: Who, Json(new): Json<NewRole>) -> Answer {
    let me: Person = app.store.person(&who.id).await?.ok_or(NOT_FOUND)?;
    app.must_manage(&who, &me.company_id).await?;
    let role: Role = query_as("insert into roles (id, actions, company_id) values ($1, $2, $3) returning *")
        .bind(new.id)
        .bind(new.actions)
        .bind(me.company_id)
        .fetch_one(&app.store.db)
        .await?;
    let answer = Json(json!(role));
    app.added(Row::Role(role)).await?;
    Ok(answer)
}

#[derive(Deserialize)]
struct GiveRole {
    role: String,
}

async fn give_role(app: App, who: Who, Path(id): Path<String>, Json(new): Json<GiveRole>) -> Answer {
    let person = app.store.person(&id).await?.ok_or(NOT_FOUND)?;
    app.must_manage(&who, &person.company_id).await?;
    if !app.store.in_company("roles", &new.role, &person.company_id).await? {
        return Err(NOT_FOUND);
    }
    app.store.run("insert into role_members (role_id, person_id) values ($1, $2)", &[&new.role, &id]).await?;
    app.added(Row::RoleMember(RoleMember { role_id: new.role, person_id: id })).await?;
    Ok(Json(json!({})))
}

async fn take_role(app: App, who: Who, Path((id, role)): Path<(String, String)>) -> Answer {
    let person = app.store.person(&id).await?.ok_or(NOT_FOUND)?;
    app.must_manage(&who, &person.company_id).await?;
    let gone: Option<RoleMember> =
        query_as("delete from role_members where role_id = $1 and person_id = $2 returning *")
            .bind(role)
            .bind(id)
            .fetch_optional(&app.store.db)
            .await?;
    app.removed(Row::RoleMember(gone.ok_or(NOT_FOUND)?)).await?;
    Ok(Json(json!({})))
}

#[derive(Deserialize)]
struct AddMember {
    person: String,
}

impl Docs {
    async fn team(&self, who: &Who, id: &str) -> Result<Team, Refused> {
        let team: Option<Team> =
            query_as("select * from teams where id = $1").bind(id).fetch_optional(&self.store.db).await?;
        let team = team.ok_or(NOT_FOUND)?;
        self.must_manage(who, &team.company_id).await?;
        Ok(team)
    }
}

async fn add_member(app: App, who: Who, Path(id): Path<String>, Json(new): Json<AddMember>) -> Answer {
    let team = app.team(&who, &id).await?;
    if !app.store.in_company("people", &new.person, &team.company_id).await? {
        return Err(NOT_FOUND);
    }
    app.store.run("insert into team_members (team_id, person_id) values ($1, $2)", &[&id, &new.person]).await?;
    app.added(Row::TeamMember(TeamMember { team_id: team.id, person_id: new.person })).await?;
    Ok(Json(json!({})))
}

async fn remove_member(app: App, who: Who, Path((id, person)): Path<(String, String)>) -> Answer {
    app.team(&who, &id).await?;
    let gone: Option<TeamMember> =
        query_as("delete from team_members where team_id = $1 and person_id = $2 returning *")
            .bind(id)
            .bind(person)
            .fetch_optional(&app.store.db)
            .await?;
    app.removed(Row::TeamMember(gone.ok_or(NOT_FOUND)?)).await?;
    Ok(Json(json!({})))
}

#[tokio::main]
async fn main() -> Result<()> {
    let tool = env::var("TOOL")?;
    let store = Store::open(&tool).await?;
    store.reset().await?;
    let authz: Box<dyn Authz> = match tool.as_str() {
        "casbin" => Box::new(tools::casbin::Casbin::new(store.clone()).await?),
        "cedar" => Box::new(tools::cedar::Cedar::new(store.clone())?),
        "cerbos" => Box::new(tools::cerbos::Cerbos::new(store.clone()).await?),
        "opa" => Box::new(tools::opa::Opa::new(store.clone())?),
        "openfga" => Box::new(tools::openfga::OpenFga::new(store.clone()).await?),
        "oso" => Box::new(tools::oso::Oso::new(store.clone())?),
        "plain" => Box::new(tools::plain::Plain { store: store.clone() }),
        "spicedb" => Box::new(tools::spicedb::SpiceDb::new(store.clone()).await?),
        _ => bail!("no tool called {tool}"),
    };
    authz.start().await?;

    let router = Router::new()
        .route("/reset", post(reset))
        .route("/docs", get(list_docs).post(add_doc))
        .route("/docs/{id}", get(get_doc).patch(edit_doc).delete(delete_doc))
        .route("/docs/{id}/publish", post(publish_doc))
        .route("/docs/{id}/lock", post(lock_doc))
        .route("/docs/{id}/people", get(doc_people))
        .route("/docs/{id}/shares", post(share_doc))
        .route("/docs/{id}/shares/{who}", delete(unshare_doc))
        .route("/docs/{id}/comments", post(add_comment))
        .route("/folders/{id}/shares", post(share_folder))
        .route("/folders/{id}/shares/{who}", delete(unshare_folder))
        .route("/comments/{id}", delete(delete_comment))
        .route("/roles", post(add_role))
        .route("/people/{id}/roles", post(give_role))
        .route("/people/{id}/roles/{role}", delete(take_role))
        .route("/teams/{id}/members", post(add_member))
        .route("/teams/{id}/members/{person}", delete(remove_member))
        .with_state(Arc::new(Docs { authz, store }));
    let port = env::var("PORT").unwrap_or("55400".into());
    let listener = tokio::net::TcpListener::bind(format!("127.0.0.1:{port}")).await?;
    Ok(axum::serve(listener, router).await?)
}
