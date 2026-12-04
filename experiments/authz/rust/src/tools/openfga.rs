use anyhow::{Context, Result};
use async_trait::async_trait;
use chrono::{SecondsFormat, Utc};
use openfga_client::client::batch_check_single_result::CheckResult;
use openfga_client::client::{
    AuthorizationModel, BatchCheckItem, CheckRequestTupleKey, ConsistencyPreference, CreateStoreRequest,
    ListUsersRequest, Object, OpenFgaClient, OpenFgaServiceClient, RelationshipCondition, TupleKey,
    TupleKeyWithoutCondition, UserTypeFilter, WriteAuthorizationModelRequest, user,
};
use openfga_client::prost_wkt_types::Struct;
use openfga_client::tonic::transport::Channel;
use serde_json::{Value, from_str, from_value, json};
use tokio::sync::RwLock;

use crate::authz::{Authz, DOC_ACTIONS, Thing, Who};
use crate::store::{Row, Store, policy};

pub struct OpenFga {
    store: Store,
    service: OpenFgaServiceClient<Channel>,
    client: RwLock<OpenFgaClient<Channel>>,
}

impl OpenFga {
    pub async fn new(store: Store) -> Result<Self> {
        let service = OpenFgaServiceClient::connect("http://127.0.0.1:55458").await?;
        let client = RwLock::new(OpenFgaClient::new(service.clone(), "", ""));
        Ok(OpenFga { store, service, client })
    }

    async fn client(&self) -> OpenFgaClient<Channel> {
        self.client.read().await.clone()
    }
}

fn fields(value: Value) -> Result<Struct> {
    Ok(from_value(value)?)
}

fn tuples_of(row: &Row) -> Result<Vec<TupleKey>> {
    let tuple = |user: String, relation: &str, object: String| TupleKey {
        user,
        relation: relation.into(),
        object,
        condition: None,
    };
    Ok(match row {
        Row::Person(row) if row.role == "guest" => vec![],
        Row::Person(row) => {
            vec![tuple(format!("person:{}", row.id), &row.role, format!("company:{}", row.company_id))]
        }
        Row::TeamMember(row) => {
            vec![tuple(format!("person:{}", row.person_id), "member", format!("team:{}", row.team_id))]
        }
        Row::Folder(row) => {
            let folder = format!("folder:{}", row.id);
            let mut tuples = vec![
                tuple(format!("company:{}", row.company_id), "company", folder.clone()),
                tuple(format!("person:{}", row.owner_id), "owner", folder.clone()),
            ];
            if let Some(parent) = &row.parent_id {
                tuples.push(tuple(format!("folder:{parent}"), "parent", folder));
            }
            tuples
        }
        Row::Doc(row) => {
            let doc = format!("doc:{}", row.id);
            let mut tuples = vec![
                tuple(format!("company:{}", row.company_id), "company", doc.clone()),
                tuple(format!("folder:{}", row.folder_id), "folder", doc.clone()),
                tuple(format!("person:{}", row.author_id), "author", doc.clone()),
            ];
            if row.status == "published" {
                tuples.push(tuple(format!("company:{}", row.company_id), "published", doc.clone()));
            }
            if row.locked {
                tuples.push(tuple("person:*".into(), "locked", doc));
            }
            tuples
        }
        Row::Comment(row) => {
            let comment = format!("comment:{}", row.id);
            vec![
                tuple(format!("doc:{}", row.doc_id), "doc", comment.clone()),
                tuple(format!("person:{}", row.author_id), "author", comment),
            ]
        }
        Row::Share(row) => {
            let who = if row.who.starts_with("team:") { format!("{}#member", row.who) } else { row.who.clone() };
            let mut share = tuple(who, &row.role, row.thing.clone());
            if let Some(end) = row.expires_at {
                let until = end.to_rfc3339_opts(SecondsFormat::Millis, true);
                let context = Some(fields(json!({ "until": until }))?);
                share.condition = Some(RelationshipCondition { name: "not_ended".into(), context });
            }
            vec![share]
        }
        Row::Role(row) => {
            let allow = |action: &String| {
                let company = format!("company:{}", row.company_id);
                tuple(format!("role:{}#member", row.id), &format!("can_{action}"), company)
            };
            row.actions.iter().map(allow).collect()
        }
        Row::RoleMember(row) => {
            vec![tuple(format!("person:{}", row.person_id), "member", format!("role:{}", row.role_id))]
        }
    })
}

/// Goes with every question, for shares that end.
fn now() -> Result<Struct> {
    fields(json!({ "now": Utc::now().to_rfc3339_opts(SecondsFormat::Millis, true) }))
}

/// What an agent may do isn't in OpenFGA. agent_can is the app checking it.
#[async_trait]
impl Authz for OpenFga {
    async fn start(&self) -> Result<()> {
        let mut service = self.service.clone();
        let store_id = service.create_store(CreateStoreRequest { name: "docs".into() }).await?.into_inner().id;
        let model: AuthorizationModel = from_str(&policy("openfga/model.json")?)?;
        let request = WriteAuthorizationModelRequest {
            store_id: store_id.clone(),
            type_definitions: model.type_definitions,
            schema_version: model.schema_version,
            conditions: model.conditions,
        };
        let model_id = service.write_authorization_model(request).await?.into_inner().authorization_model_id;
        // Without this preference OpenFGA may answer from its cache.
        let client =
            OpenFgaClient::new(service, &store_id, &model_id).set_consistency(ConsistencyPreference::HigherConsistency);
        *self.client.write().await = client.clone();

        let mut tuples = vec![];
        for row in self.store.everything().await? {
            tuples.extend(tuples_of(&row)?);
        }
        for some in tuples.chunks(100) {
            client.write(some.to_vec(), None).await?;
        }
        Ok(())
    }

    async fn changed(&self, before: Option<&Row>, after: Option<&Row>) -> Result<()> {
        let old = before.map(tuples_of).transpose()?.unwrap_or_default();
        let new = after.map(tuples_of).transpose()?.unwrap_or_default();
        let gone = old.iter().filter(|tuple| !new.contains(tuple)).cloned().map(|tuple| TupleKeyWithoutCondition {
            user: tuple.user,
            relation: tuple.relation,
            object: tuple.object,
        });
        let gone: Vec<_> = gone.collect();
        let added: Vec<_> = new.into_iter().filter(|tuple| !old.contains(tuple)).collect();
        // One request can't delete a tuple and write it again with a new end date, so this is two.
        let client = self.client().await;
        if !gone.is_empty() {
            client.write(None, gone).await?;
        }
        if !added.is_empty() {
            client.write(added, None).await?;
        }
        Ok(())
    }

    async fn can(&self, who: &Who, action: &str, thing: &Thing) -> Result<bool> {
        if !who.agent_can(action) {
            return Ok(false);
        }
        let asked = CheckRequestTupleKey {
            user: format!("person:{}", who.id),
            relation: action.into(),
            object: thing.to_string(),
        };
        Ok(self.client().await.check(asked, None, now()?, false).await?)
    }

    async fn allowed(&self, who: &Who, doc: &str) -> Result<Vec<String>> {
        let now = now()?;
        let answers = self
            .client()
            .await
            .batch_check(DOC_ACTIONS.map(|action| BatchCheckItem {
                tuple_key: Some(CheckRequestTupleKey {
                    user: format!("person:{}", who.id),
                    relation: action.into(),
                    object: format!("doc:{doc}"),
                }),
                contextual_tuples: None,
                context: Some(now.clone()),
                correlation_id: action.into(),
            }))
            .await?;
        let yes = |action: &&str| who.agent_can(action) && matches!(answers[*action], CheckResult::Allowed(true));
        Ok(DOC_ACTIONS.into_iter().filter(yes).map(String::from).collect())
    }

    async fn docs(&self, who: &Who) -> Result<Vec<String>> {
        if !who.agent_can("view") {
            return Ok(vec![]);
        }
        let person = format!("person:{}", who.id);
        let found = self.client().await.list_objects("doc", "view", person, None, now()?).await?;
        Ok(found.into_inner().objects.iter().map(|doc| doc.trim_start_matches("doc:").into()).collect())
    }

    /// The client has no helper for this one, so it's the raw request.
    async fn people(&self, doc: &str) -> Result<Vec<String>> {
        let client = self.client().await;
        let request = ListUsersRequest {
            store_id: client.store_id().into(),
            authorization_model_id: client.authorization_model_id().into(),
            object: Some(Object { r#type: "doc".into(), id: doc.into() }),
            relation: "view".into(),
            user_filters: vec![UserTypeFilter { r#type: "person".into(), relation: String::new() }],
            contextual_tuples: vec![],
            context: Some(now()?),
            consistency: ConsistencyPreference::HigherConsistency.into(),
        };
        let users = client.client().list_users(request).await?.into_inner().users;
        let person = |found: openfga_client::client::User| match found.user.context("a user")? {
            user::User::Object(person) => Ok(person.id),
            other => anyhow::bail!("not a person: {other:?}"),
        };
        users.into_iter().map(person).collect()
    }
}
