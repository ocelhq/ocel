use anyhow::Result;
use async_trait::async_trait;
use chrono::{DateTime, Utc};
use spicedb_grpc_tonic::v1::check_permission_response::Permissionship;
use spicedb_grpc_tonic::v1::consistency::Requirement;
use spicedb_grpc_tonic::v1::permissions_service_client::PermissionsServiceClient;
use spicedb_grpc_tonic::v1::relationship_update::Operation;
use spicedb_grpc_tonic::v1::schema_service_client::SchemaServiceClient;
use spicedb_grpc_tonic::v1::{
    CheckBulkPermissionsRequest, CheckBulkPermissionsRequestItem, CheckPermissionRequest, Consistency,
    DeleteRelationshipsRequest, LookupResourcesRequest, LookupSubjectsRequest, ObjectReference, Relationship,
    RelationshipFilter, RelationshipUpdate, SubjectReference, WriteRelationshipsRequest, WriteSchemaRequest,
    check_bulk_permissions_pair,
};
use tonic::service::Interceptor;
use tonic::service::interceptor::InterceptedService;
use tonic::transport::Channel;
use tonic::{Request, Status};

use crate::authz::{Authz, DOC_ACTIONS, Thing, Who};
use crate::store::{Row, Store, policy};

#[derive(Clone)]
struct Token;

impl Interceptor for Token {
    fn call(&mut self, mut request: Request<()>) -> Result<Request<()>, Status> {
        request.metadata_mut().insert("authorization", "Bearer local".parse().unwrap());
        Ok(request)
    }
}

type Connection = InterceptedService<Channel, Token>;

pub struct SpiceDb {
    store: Store,
    schema: SchemaServiceClient<Connection>,
    client: PermissionsServiceClient<Connection>,
}

impl SpiceDb {
    pub async fn new(store: Store) -> Result<Self> {
        let channel = Channel::from_static("http://127.0.0.1:55451").connect().await?;
        Ok(SpiceDb {
            store,
            schema: SchemaServiceClient::with_interceptor(channel.clone(), Token),
            client: PermissionsServiceClient::with_interceptor(channel, Token),
        })
    }
}

/// A relationship, as in doc:roadmap#viewer@team:design#member
struct Tuple {
    resource: String,
    relation: String,
    subject: String,
    until: Option<DateTime<Utc>>,
}

impl Tuple {
    fn same(&self, other: &Tuple) -> bool {
        (&self.resource, &self.relation, &self.subject) == (&other.resource, &other.relation, &other.subject)
    }
}

fn tuples_of(row: &Row) -> Vec<Tuple> {
    let tuple = |resource: String, relation: &str, subject: String| Tuple {
        resource,
        relation: relation.into(),
        subject,
        until: None,
    };
    match row {
        Row::Person(row) if row.role == "guest" => vec![],
        Row::Person(row) => {
            vec![tuple(format!("company:{}", row.company_id), &row.role, format!("person:{}", row.id))]
        }
        Row::TeamMember(row) => {
            vec![tuple(format!("team:{}", row.team_id), "member", format!("person:{}", row.person_id))]
        }
        Row::Folder(row) => {
            let folder = format!("folder:{}", row.id);
            let mut tuples = vec![
                tuple(folder.clone(), "company", format!("company:{}", row.company_id)),
                tuple(folder.clone(), "owner", format!("person:{}", row.owner_id)),
            ];
            if let Some(parent) = &row.parent_id {
                tuples.push(tuple(folder, "parent", format!("folder:{parent}")));
            }
            tuples
        }
        Row::Doc(row) => {
            let doc = format!("doc:{}", row.id);
            let mut tuples = vec![
                tuple(doc.clone(), "company", format!("company:{}", row.company_id)),
                tuple(doc.clone(), "folder", format!("folder:{}", row.folder_id)),
                tuple(doc.clone(), "author", format!("person:{}", row.author_id)),
            ];
            if row.status == "published" {
                tuples.push(tuple(doc.clone(), "published", format!("company:{}", row.company_id)));
            }
            if row.locked {
                tuples.push(tuple(doc, "locked", "person:*".into()));
            }
            tuples
        }
        Row::Comment(row) => {
            let comment = format!("comment:{}", row.id);
            vec![
                tuple(comment.clone(), "doc", format!("doc:{}", row.doc_id)),
                tuple(comment, "author", format!("person:{}", row.author_id)),
            ]
        }
        Row::Share(row) => {
            let who = if row.who.starts_with("team:") { format!("{}#member", row.who) } else { row.who.clone() };
            vec![Tuple { until: row.expires_at, ..tuple(row.thing.clone(), &row.role, who) }]
        }
        Row::Role(row) => {
            let allow = |action: &String| {
                let who = format!("role:{}#member", row.id);
                tuple(format!("company:{}", row.company_id), &format!("can_{action}"), who)
            };
            row.actions.iter().map(allow).collect()
        }
        Row::RoleMember(row) => {
            vec![tuple(format!("role:{}", row.role_id), "member", format!("person:{}", row.person_id))]
        }
    }
}

fn object(of: &str) -> Option<ObjectReference> {
    let (kind, id) = of.split_once(':')?;
    Some(ObjectReference { object_type: kind.into(), object_id: id.into() })
}

fn subject(of: &str) -> Option<SubjectReference> {
    let (of, relation) = of.split_once('#').unwrap_or((of, ""));
    Some(SubjectReference { object: object(of), optional_relation: relation.into() })
}

fn update(operation: Operation, tuple: &Tuple) -> RelationshipUpdate {
    RelationshipUpdate {
        operation: operation.into(),
        relationship: Some(Relationship {
            resource: object(&tuple.resource),
            relation: tuple.relation.clone(),
            subject: subject(&tuple.subject),
            optional_expires_at: tuple.until.map(|end| prost_types::Timestamp {
                seconds: end.timestamp(),
                nanos: end.timestamp_subsec_nanos() as i32,
            }),
            ..Default::default()
        }),
    }
}

/// Makes SpiceDB answer from its latest data. Without it an answer may be a few seconds old, so
/// someone you just removed still gets in.
fn now() -> Option<Consistency> {
    Some(Consistency { requirement: Some(Requirement::FullyConsistent(true)) })
}

const YES: i32 = Permissionship::HasPermission as i32;

/// What an agent may do isn't in SpiceDB. agent_can is the app checking it.
#[async_trait]
impl Authz for SpiceDb {
    async fn start(&self) -> Result<()> {
        self.schema.clone().write_schema(WriteSchemaRequest { schema: policy("spicedb/schema.zed")? }).await?;
        for kind in ["team", "role", "company", "folder", "doc", "comment"] {
            let everything = RelationshipFilter { resource_type: kind.into(), ..Default::default() };
            let request = DeleteRelationshipsRequest { relationship_filter: Some(everything), ..Default::default() };
            self.client.clone().delete_relationships(request).await?;
        }
        let rows = self.store.everything().await?;
        let updates = rows.iter().flat_map(tuples_of).map(|tuple| update(Operation::Touch, &tuple)).collect();
        self.client.clone().write_relationships(WriteRelationshipsRequest { updates, ..Default::default() }).await?;
        Ok(())
    }

    async fn changed(&self, before: Option<&Row>, after: Option<&Row>) -> Result<()> {
        let old: Vec<Tuple> = before.map(tuples_of).unwrap_or_default();
        let new: Vec<Tuple> = after.map(tuples_of).unwrap_or_default();
        let gone = old.iter().filter(|old| !new.iter().any(|new| new.same(old)));
        let updates = gone
            .map(|tuple| update(Operation::Delete, tuple))
            .chain(new.iter().map(|tuple| update(Operation::Touch, tuple)))
            .collect();
        self.client.clone().write_relationships(WriteRelationshipsRequest { updates, ..Default::default() }).await?;
        Ok(())
    }

    async fn can(&self, who: &Who, action: &str, thing: &Thing) -> Result<bool> {
        if !who.agent_can(action) {
            return Ok(false);
        }
        let request = CheckPermissionRequest {
            resource: object(&thing.to_string()),
            permission: action.into(),
            subject: subject(&format!("person:{}", who.id)),
            consistency: now(),
            ..Default::default()
        };
        Ok(self.client.clone().check_permission(request).await?.into_inner().permissionship == YES)
    }

    async fn allowed(&self, who: &Who, doc: &str) -> Result<Vec<String>> {
        let item = |action: &str| CheckBulkPermissionsRequestItem {
            resource: object(&format!("doc:{doc}")),
            permission: action.into(),
            subject: subject(&format!("person:{}", who.id)),
            ..Default::default()
        };
        let request = CheckBulkPermissionsRequest {
            consistency: now(),
            items: DOC_ACTIONS.map(item).into(),
            ..Default::default()
        };
        let pairs = self.client.clone().check_bulk_permissions(request).await?.into_inner().pairs;
        let has = |pair: &check_bulk_permissions_pair::Response| match pair {
            check_bulk_permissions_pair::Response::Item(item) => item.permissionship == YES,
            check_bulk_permissions_pair::Response::Error(_) => false,
        };
        Ok(DOC_ACTIONS
            .into_iter()
            .zip(pairs)
            .filter(|(action, pair)| who.agent_can(action) && pair.response.as_ref().is_some_and(has))
            .map(|(action, _)| action.into())
            .collect())
    }

    async fn docs(&self, who: &Who) -> Result<Vec<String>> {
        if !who.agent_can("view") {
            return Ok(vec![]);
        }
        let request = LookupResourcesRequest {
            resource_object_type: "doc".into(),
            permission: "view".into(),
            subject: subject(&format!("person:{}", who.id)),
            consistency: now(),
            ..Default::default()
        };
        let mut found = self.client.clone().lookup_resources(request).await?.into_inner();
        let mut docs = vec![];
        while let Some(doc) = found.message().await? {
            docs.push(doc.resource_object_id);
        }
        Ok(docs)
    }

    async fn people(&self, doc: &str) -> Result<Vec<String>> {
        let request = LookupSubjectsRequest {
            resource: object(&format!("doc:{doc}")),
            permission: "view".into(),
            subject_object_type: "person".into(),
            consistency: now(),
            ..Default::default()
        };
        let mut found = self.client.clone().lookup_subjects(request).await?.into_inner();
        let mut people = vec![];
        while let Some(person) = found.message().await? {
            people.extend(person.subject.map(|subject| subject.subject_object_id));
        }
        Ok(people)
    }
}
