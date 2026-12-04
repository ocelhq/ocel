use anyhow::Result;
use async_trait::async_trait;
use regorus::{Engine, Value};
use serde_json::{from_str, json};

use crate::authz::{Authz, Kind, Thing, Who};
use crate::store::{Store, policy};

/// OPA has no Rust client. This is regorus, Microsoft's own version of OPA's language, which runs
/// the same policy inside the app.
pub struct Opa {
    store: Store,
    engine: Engine,
}

impl Opa {
    pub fn new(store: Store) -> Result<Self> {
        let mut engine = Engine::new();
        engine.add_policy("app.rego".into(), policy("opa/app.rego")?)?;
        Ok(Opa { store, engine })
    }

    /// It knows nothing about the app. Every question carries the person and the thing.
    async fn ask(&self, who: &Who, thing: &Thing) -> Result<Vec<String>> {
        let Some(me) = self.store.facts(&who.id).await? else { return Ok(vec![]) };
        let mut input = json!({ "user": me });
        if let Some(only) = &who.only {
            input["only"] = json!(only);
        }
        match thing.kind {
            Kind::Company => input["company"] = json!({ "id": thing.id }),
            Kind::Folder => input["folder"] = json!(self.store.folder(&thing.id).await?),
            Kind::Doc => input["docs"] = json!(self.store.doc(&thing.id).await?),
            Kind::Comment => {
                if let Some((comment, doc)) = self.store.comment(&thing.id).await? {
                    input["comment"] = json!(comment);
                    input["docs"] = json!(doc);
                }
            }
        }
        let mut engine = self.engine.clone();
        engine.set_input(Value::from_json_str(&input.to_string())?);
        Ok(from_str(&engine.eval_rule(format!("data.app.{}", thing.kind))?.to_json_str()?)?)
    }
}

#[async_trait]
impl Authz for Opa {
    async fn can(&self, who: &Who, action: &str, thing: &Thing) -> Result<bool> {
        Ok(self.ask(who, thing).await?.iter().any(|one| one == action))
    }

    async fn allowed(&self, who: &Who, doc: &str) -> Result<Vec<String>> {
        self.ask(who, &Thing::doc(doc)).await
    }

    /// OPA can turn a rule into SQL and regorus can't, so this checks every doc in the company.
    async fn docs(&self, who: &Who) -> Result<Vec<String>> {
        let mut docs = vec![];
        for doc in self.store.company_docs(&who.id).await? {
            if self.can(who, "view", &Thing::doc(&doc.id)).await? {
                docs.push(doc.id);
            }
        }
        Ok(docs)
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
