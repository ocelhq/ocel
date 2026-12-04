use anyhow::{Context, Result, bail};
use async_trait::async_trait;
use cerbos::genpb::cerbos::engine::v1::plan_resources_filter::expression::{Operand, operand::Node};
use cerbos::genpb::google::protobuf::value::Kind as Value;
use cerbos::sdk::attr::{ListVal, attr};
use cerbos::sdk::model::{PlanResourcesFilter, Principal, Resource, ResourceKind, ResourceList};
use cerbos::sdk::{CerbosAsyncClient, CerbosClientOptions, CerbosEndpoint};
use sqlx::{Postgres, QueryBuilder};
use tokio::sync::Mutex;

use crate::authz::{Authz, DOC_ACTIONS, Kind, Thing, Who};
use crate::store::{Doc, Store};

pub struct Cerbos {
    store: Store,
    /// Asking takes the client for itself and it can't be cloned, so this does one question at a time.
    client: Mutex<CerbosAsyncClient>,
}

impl Cerbos {
    pub async fn new(store: Store) -> Result<Self> {
        let options = CerbosClientOptions::new(CerbosEndpoint::HostPort("127.0.0.1", 55454)).with_plaintext();
        Ok(Cerbos { store, client: Mutex::new(CerbosAsyncClient::new(options).await?) })
    }

    /// Cerbos knows nothing about the app. Every question carries the person and the thing.
    async fn principal(&self, id: &str) -> Result<Option<Principal>> {
        Ok(self.store.facts(id).await?.map(|me| {
            Principal::new(me.id, [me.role]).with_attributes([
                attr("companyId", me.company_id),
                attr("actions", ListVal(me.actions)),
                attr("owns", ListVal(me.owns)),
                attr("editsFolders", ListVal(me.edits_folders)),
                attr("viewsFolders", ListVal(me.views_folders)),
                attr("editsDocs", ListVal(me.edits_docs)),
                attr("viewsDocs", ListVal(me.views_docs)),
            ])
        }))
    }

    async fn resource(&self, thing: &Thing) -> Result<Option<Resource>> {
        let found = Resource::new(&*thing.id, thing.kind.to_string());
        Ok(match thing.kind {
            Kind::Company => Some(found),
            Kind::Folder => {
                self.store.folder(&thing.id).await?.map(|folder| found.add_attr("companyId", folder.company_id))
            }
            Kind::Doc => self.store.doc(&thing.id).await?.map(|doc| with_doc(found, doc)),
            Kind::Comment => {
                let comment = self.store.comment(&thing.id).await?;
                comment.map(|(comment, doc)| with_doc(found, doc).add_attr("writtenBy", comment.author_id))
            }
        })
    }
}

fn with_doc(resource: Resource, doc: Doc) -> Resource {
    resource.with_attributes([
        attr("id", doc.id),
        attr("companyId", doc.company_id),
        attr("folderId", doc.folder_id),
        attr("authorId", doc.author_id),
        attr("status", doc.status),
        attr("locked", doc.locked),
    ])
}

/// Cerbos has no adapter for Rust that makes its conditions SQL, so this is one.
fn write(sql: &mut QueryBuilder<Postgres>, operand: &Operand) -> Result<()> {
    match operand.node.as_ref().context("an operand")? {
        Node::Variable(name) => {
            sql.push(match name.as_str() {
                "request.resource.attr.id" => "id",
                "request.resource.attr.companyId" => "company_id",
                "request.resource.attr.folderId" => "folder_id",
                "request.resource.attr.authorId" => "author_id",
                "request.resource.attr.status" => "status",
                "request.resource.attr.locked" => "locked",
                _ => bail!("no column for {name}"),
            });
        }
        Node::Value(value) => match value.kind.as_ref().context("a value")? {
            Value::StringValue(text) => {
                sql.push_bind(text.clone());
            }
            Value::BoolValue(yes) => {
                sql.push_bind(*yes);
            }
            Value::ListValue(list) => {
                let texts = list.values.iter().map(|value| match &value.kind {
                    Some(Value::StringValue(text)) => Ok(text.clone()),
                    other => bail!("no SQL for {other:?}"),
                });
                sql.push_bind(texts.collect::<Result<Vec<_>>>()?);
            }
            other => bail!("no SQL for {other:?}"),
        },
        Node::Expression(expression) => {
            let (before, between, after) = match expression.operator.as_str() {
                "and" => ("(", " and ", ")"),
                "or" => ("(", " or ", ")"),
                "not" => ("not (", "", ")"),
                "eq" => ("(", " = ", ")"),
                "ne" => ("(", " <> ", ")"),
                "in" => ("(", " = any (", "))"),
                other => bail!("no SQL for {other}"),
            };
            sql.push(before);
            for (i, operand) in expression.operands.iter().enumerate() {
                if i > 0 {
                    sql.push(between);
                }
                write(sql, operand)?;
            }
            sql.push(after);
        }
    }
    Ok(())
}

/// A rule can't see which action was asked for, so the app checks what an agent may do.
#[async_trait]
impl Authz for Cerbos {
    async fn can(&self, who: &Who, action: &str, thing: &Thing) -> Result<bool> {
        let (Some(me), Some(what)) = (self.principal(&who.id).await?, self.resource(thing).await?) else {
            return Ok(false);
        };
        Ok(who.agent_can(action) && self.client.lock().await.is_allowed(action, me, what, None).await?)
    }

    async fn allowed(&self, who: &Who, doc: &str) -> Result<Vec<String>> {
        let (Some(me), Some(what)) = (self.principal(&who.id).await?, self.resource(&Thing::doc(doc)).await?) else {
            return Ok(vec![]);
        };
        let asked = ResourceList::new().add(what, DOC_ACTIONS);
        let answer = self.client.lock().await.check_resources(me, asked, None).await?;
        let result = answer.find(doc).context("an answer")?;
        let yes = |action: &&str| who.agent_can(action) && result.is_allowed(action);
        Ok(DOC_ACTIONS.into_iter().filter(yes).map(String::from).collect())
    }

    /// Cerbos answers with the conditions that are left, and the app turns them into SQL.
    async fn docs(&self, who: &Who) -> Result<Vec<String>> {
        let Some(me) = self.principal(&who.id).await? else { return Ok(vec![]) };
        if !who.agent_can("view") {
            return Ok(vec![]);
        }
        let plan = self.client.lock().await.plan_resources("view", me, ResourceKind::new("doc"), None).await?;
        let mut sql = QueryBuilder::new("select id from docs");
        match plan.filter() {
            PlanResourcesFilter::AlwaysDenied => return Ok(vec![]),
            PlanResourcesFilter::AlwaysAllowed => {}
            PlanResourcesFilter::Conditional(condition) => {
                sql.push(" where ");
                write(&mut sql, &condition)?;
            }
        }
        Ok(sql.build_query_scalar().fetch_all(&self.store.db).await?)
    }

    async fn people(&self, doc: &str) -> Result<Vec<String>> {
        let mut people = vec![];
        for id in self.store.colleagues(doc).await? {
            if self.can(&Who::person(&id), "view", &Thing::doc(doc)).await? {
                people.push(id);
            }
        }
        Ok(people)
    }
}
