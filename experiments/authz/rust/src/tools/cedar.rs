use std::collections::HashMap;

use anyhow::{Context as _, Result, anyhow, bail};
use async_trait::async_trait;
use cedar_policy::{
    Authorizer, Context, Decision, Entities, EntityId, EntityTypeName, EntityUid, PolicyId, PolicySet, Request, Schema,
    SlotId, ValidationMode, Validator,
};
use serde_json::{Value, json};

use crate::authz::{Authz, DOC_ACTIONS, Kind, Thing, Who};
use crate::store::{Comment, Doc, Store, policy};

pub struct Cedar {
    store: Store,
    schema: Schema,
    policies: PolicySet,
}

impl Cedar {
    /// A typo in a field or an action is caught here, before anyone asks anything.
    pub fn new(store: Store) -> Result<Self> {
        let schema = policy("cedar/schema.cedarschema")?.parse()?;
        let mut policies: PolicySet = policy("cedar/policies.cedar")?.parse()?;
        // Cedar numbers the templates. Linking one takes a name, so this reads it from @id.
        let templates: PolicySet = policy("cedar/templates.cedar")?.parse()?;
        for template in templates.templates() {
            let name = template.annotation("id").context("a template without @id")?;
            policies.add_template(template.new_id(PolicyId::new(name)))?;
        }
        let checked = Validator::new(Schema::clone(&schema)).validate(&policies, ValidationMode::default());
        if !checked.validation_passed() {
            bail!("{checked}");
        }
        Ok(Cedar { store, schema, policies })
    }

    /// Cedar stores nothing. The app loads what the question might need.
    async fn load(&self, who: &Who) -> Result<Option<Asking<'_>>> {
        let Some(me) = self.store.person(&who.id).await? else { return Ok(None) };
        let held = self.store.held(&who.id).await?;
        let (person, company) = (format!("person:{}", me.id), format!("company:{}", me.company_id));

        let teams = held.teams.iter().map(|team| format!("team:{team}"));
        let groups: Vec<String> = teams.chain(held.roles.iter().map(|role| format!("role:{}", role.id))).collect();
        let mut entities = vec![entity(&person, &groups, json!({ "company": of(&company), "role": me.role }))];
        for folder in self.store.folders_in(&me.company_id).await? {
            let parent = folder.parent_id.map_or(company.clone(), |parent| format!("folder:{parent}"));
            entities.push(entity(&format!("folder:{}", folder.id), &[parent], json!({})));
        }

        let mut policies = self.policies.clone();
        let mut links = 0;
        let mut link = |template: &str, principal: &str, resource: &str| -> Result<()> {
            links += 1;
            let values = HashMap::from([(SlotId::principal(), uid(principal)?), (SlotId::resource(), uid(resource)?)]);
            Ok(policies.link(PolicyId::new(template), PolicyId::new(format!("{template}-{links}")), values)?)
        };
        for folder in &held.owns {
            link("owner", &person, &format!("folder:{folder}"))?;
            link("owner_comments", &person, &format!("folder:{folder}"))?;
        }
        for share in &held.shares {
            link(&share.role, &share.who, &share.thing)?;
            if share.role == "editor" {
                link("editor_comments", &share.who, &share.thing)?;
            }
        }
        for role in &held.roles {
            for action in &role.actions {
                link(&format!("can_{action}"), &format!("role:{}", role.id), &company)?;
                if action == "edit" {
                    link("can_edit_comments", &format!("role:{}", role.id), &company)?;
                }
            }
        }
        Ok(Some(Asking { person, only: who.only.clone(), policies, entities, schema: &self.schema }))
    }
}

fn kind(name: &str) -> String {
    name[..1].to_uppercase() + &name[1..]
}

fn uid(name: &str) -> Result<EntityUid> {
    let (type_, id) = name.split_once(':').context("type:id")?;
    Ok(EntityUid::from_type_name_and_id(kind(type_).parse::<EntityTypeName>()?, EntityId::new(id)))
}

fn of(name: &str) -> Value {
    let (type_, id) = name.split_once(':').unwrap_or_default();
    json!({ "__entity": { "type": kind(type_), "id": id } })
}

fn entity(name: &str, parents: &[String], attrs: Value) -> Value {
    let parents: Vec<Value> = parents.iter().map(|parent| of(parent)).collect();
    json!({ "uid": of(name), "parents": parents, "attrs": attrs })
}

struct Asking<'a> {
    person: String,
    only: Option<Vec<String>>,
    policies: PolicySet,
    entities: Vec<Value>,
    schema: &'a Schema,
}

impl Asking<'_> {
    fn add_doc(&mut self, doc: &Doc) {
        let attrs = json!({
            "company": of(&format!("company:{}", doc.company_id)),
            "author": of(&format!("person:{}", doc.author_id)),
            "published": doc.status == "published",
            "locked": doc.locked,
        });
        self.entities.push(entity(&format!("doc:{}", doc.id), &[format!("folder:{}", doc.folder_id)], attrs));
    }

    fn add_comment(&mut self, comment: &Comment) {
        let doc = format!("doc:{}", comment.doc_id);
        let attrs = json!({ "doc": of(&doc), "author": of(&format!("person:{}", comment.author_id)) });
        self.entities.push(entity(&format!("comment:{}", comment.id), &[doc], attrs));
    }

    fn entities(&self) -> Result<Entities> {
        Ok(Entities::from_json_value(json!(self.entities), Some(self.schema))?)
    }

    fn ask(&self, entities: &Entities, name: &str, thing: &Thing) -> Result<bool> {
        let action: EntityUid = format!("Action::\"{name}\"").parse()?;
        let mut context = json!({ "action": name });
        if let Some(only) = &self.only {
            context["only"] = json!(only);
        }
        let context = Context::from_json_value(context, Some((self.schema, &action)))?;
        let request = Request::new(uid(&self.person)?, action, uid(&thing.to_string())?, context, Some(self.schema))?;
        let answer = Authorizer::new().is_authorized(&request, &self.policies, entities);
        // A policy that fails is skipped, and a skipped forbid lets people in.
        if let Some(error) = answer.diagnostics().errors().next() {
            return Err(anyhow!("{error}"));
        }
        Ok(answer.decision() == Decision::Allow)
    }
}

#[async_trait]
impl Authz for Cedar {
    async fn can(&self, who: &Who, action: &str, thing: &Thing) -> Result<bool> {
        let Some(mut me) = self.load(who).await? else { return Ok(false) };
        match thing.kind {
            Kind::Doc => {
                let Some(doc) = self.store.doc(&thing.id).await? else { return Ok(false) };
                me.add_doc(&doc);
            }
            Kind::Comment => {
                let Some((comment, doc)) = self.store.comment(&thing.id).await? else { return Ok(false) };
                me.add_doc(&doc);
                me.add_comment(&comment);
            }
            Kind::Folder | Kind::Company => {}
        }
        me.ask(&me.entities()?, action, thing)
    }

    async fn allowed(&self, who: &Who, id: &str) -> Result<Vec<String>> {
        let (Some(mut me), Some(doc)) = (self.load(who).await?, self.store.doc(id).await?) else {
            return Ok(vec![]);
        };
        me.add_doc(&doc);
        let entities = me.entities()?;
        let mut allowed = vec![];
        for action in DOC_ACTIONS {
            if me.ask(&entities, action, &Thing::doc(id))? {
                allowed.push(action.into());
            }
        }
        Ok(allowed)
    }

    /// There is no "what can they see?", so every doc in the company is loaded and checked.
    async fn docs(&self, who: &Who) -> Result<Vec<String>> {
        let Some(mut me) = self.load(who).await? else { return Ok(vec![]) };
        let docs = self.store.company_docs(&who.id).await?;
        for doc in &docs {
            me.add_doc(doc);
        }
        let entities = me.entities()?;
        let mut seen = vec![];
        for doc in docs {
            if me.ask(&entities, "view", &Thing::doc(&doc.id))? {
                seen.push(doc.id);
            }
        }
        Ok(seen)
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
