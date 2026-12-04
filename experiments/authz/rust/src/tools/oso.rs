use anyhow::{Context, Result};
use async_trait::async_trait;
use oso_cloud::{Fact, Value, fact};

use crate::authz::{Authz, Thing, Who};
use crate::store::{Row, Store, policy};

pub struct Oso {
    store: Store,
    client: oso_cloud::Oso,
}

impl Oso {
    /// This is the address and key of Oso's own dev server. The real thing is a hosted service.
    pub fn new(store: Store) -> Result<Self> {
        let client = oso_cloud::Oso::new_with_url("http://127.0.0.1:55456", "e_0123456789_12345_osotesttoken01xiIn")?;
        Ok(Oso { store, client })
    }
}

/// How many values each kind of fact has, to clear them all.
const SIZES: [(&str, usize); 9] = [
    ("has_role", 3),
    ("has_relation", 3),
    ("in_team", 2),
    ("is_published", 1),
    ("is_locked", 1),
    ("shared", 3),
    ("shared_until", 4),
    ("role_allows", 3),
    ("has_custom_role", 2),
];

fn value(of: &str) -> Value<'static> {
    let (kind, id) = of.split_once(':').unwrap_or_default();
    let kind = match kind {
        "person" => "Person",
        "team" => "Team",
        "folder" => "Folder",
        "doc" => "Doc",
        "comment" => "Comment",
        _ => "Company",
    };
    Value::new(kind, id.to_string())
}

fn facts_of(row: &Row) -> Vec<Fact<'_>> {
    match row {
        Row::Person(row) if row.role == "guest" => vec![],
        Row::Person(row) => {
            vec![fact!("has_role", Person { &*row.id }, &*row.role, Company { &*row.company_id })]
        }
        Row::TeamMember(row) => vec![fact!("in_team", Person { &*row.person_id }, Team { &*row.team_id })],
        Row::Folder(row) => {
            let mut facts = vec![
                fact!("has_relation", Folder { &*row.id }, "company", Company { &*row.company_id }),
                fact!("has_role", Person { &*row.owner_id }, "owner", Folder { &*row.id }),
            ];
            if let Some(parent) = &row.parent_id {
                facts.push(fact!("has_relation", Folder { &*row.id }, "parent", Folder { &**parent }));
            }
            facts
        }
        Row::Doc(row) => {
            let mut facts = vec![
                fact!("has_relation", Doc { &*row.id }, "company", Company { &*row.company_id }),
                fact!("has_relation", Doc { &*row.id }, "folder", Folder { &*row.folder_id }),
                fact!("has_role", Person { &*row.author_id }, "author", Doc { &*row.id }),
            ];
            if row.status == "published" {
                facts.push(fact!("is_published", Doc { &*row.id }));
            }
            if row.locked {
                facts.push(fact!("is_locked", Doc { &*row.id }));
            }
            facts
        }
        Row::Comment(row) => vec![
            fact!("has_relation", Comment { &*row.id }, "doc", Doc { &*row.doc_id }),
            fact!("has_role", Person { &*row.author_id }, "author", Comment { &*row.id }),
        ],
        Row::Share(row) => {
            let (who, thing) = (value(&row.who), value(&row.thing));
            vec![match row.expires_at {
                Some(end) => fact!("shared_until", who, &*row.role, thing, end.timestamp()),
                None => fact!("shared", who, &*row.role, thing),
            }]
        }
        Row::Role(row) => {
            let allow = |action: &'_ String| -> Fact<'static> {
                let company = value(&format!("company:{}", row.company_id));
                fact!("role_allows", CustomRole { row.id.clone() }, action.clone(), company)
            };
            row.actions.iter().map(allow).collect()
        }
        Row::RoleMember(row) => {
            vec![fact!("has_custom_role", Person { &*row.person_id }, CustomRole { &*row.role_id })]
        }
    }
}

/// What an agent may do isn't in Oso. agent_can is the app checking it.
#[async_trait]
impl Authz for Oso {
    async fn start(&self) -> Result<()> {
        self.client.policy(&policy("oso/policy.polar")?).await?;
        let everything = |(name, size): (&str, usize)| Fact { predicate: name.into(), args: vec![Value::any(); size] };
        let rows = self.store.everything().await?;
        let facts: Vec<Fact> = rows.iter().flat_map(facts_of).collect();
        self.client.bulk(&SIZES.map(everything), &facts).await?;
        Ok(())
    }

    async fn changed(&self, before: Option<&Row>, after: Option<&Row>) -> Result<()> {
        let old = before.map(facts_of).unwrap_or_default();
        let new = after.map(facts_of).unwrap_or_default();
        self.client.bulk(&old, &new).await?;
        Ok(())
    }

    async fn can(&self, who: &Who, action: &str, thing: &Thing) -> Result<bool> {
        let person = Value::new("Person", &*who.id);
        Ok(who.agent_can(action) && self.client.authorize(person, action, value(&thing.to_string())).await?)
    }

    async fn allowed(&self, who: &Who, doc: &str) -> Result<Vec<String>> {
        let mut actions = self.client.actions(Value::new("Person", &*who.id), Value::new("Doc", doc)).await?;
        actions.retain(|action| who.agent_can(action));
        Ok(actions)
    }

    async fn docs(&self, who: &Who) -> Result<Vec<String>> {
        if !who.agent_can("view") {
            return Ok(vec![]);
        }
        Ok(self.client.list(Value::new("Person", &*who.id), "view", "Doc").await?)
    }

    async fn people(&self, doc: &str) -> Result<Vec<String>> {
        let asked = fact!("allow", Value::any_of_type("Person"), "view", Doc { doc });
        let found = self.client.query(&asked).await?;
        let person = |fact: Fact| fact.args.first().and_then(|person| person.id.as_deref().map(String::from));
        found.into_iter().map(|fact| person(fact).context("a person")).collect()
    }
}
