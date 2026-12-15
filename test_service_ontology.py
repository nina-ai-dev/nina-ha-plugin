"""Run with METISC and NINA_NARRATIVES set to a checkout with the ontology."""
import os
import shutil
import sys
from pathlib import Path

import yaml

ROOT = Path(__file__).resolve().parent
NINA = Path(os.environ.get("NINA_NARRATIVES", ROOT.parent / "nina-narratives")) / "ontology"
sys.path.insert(0, str(NINA))
import check
import ports


def test_automation_configuration_deeds(tmp_path):
    services = yaml.safe_load((ROOT / "ontology/services.yaml").read_text())
    deeds = yaml.safe_load((ROOT / "ontology/automations.yaml").read_text())
    entities = services["entities"]
    for entity in entities.values():
        assert set(entity.get("links", {}).values()) <= entities.keys()
    for operation in services["operations"].values():
        assert operation["entity"] in entities
    writes = {k for k, op in services["operations"].items() if op["effect"] != "read"}
    assert writes == deeds["operations"].keys()
    catalog = shutil.copytree(NINA, tmp_path / "ontology", symlinks=True)
    bwd, _ = check.schema(catalog)
    tables, errors = check.extents(catalog, ["classes", "activity", "qualities", "evidence"], ["applying", "above", "milding", "lastingly"], bwd)
    assert not errors
    for entity in entities.values():
        if "class" in entity:
            assert (entity["class"], "thing") in tables["above"]  # her class tree: within was named above (nina-narratives 2c97de3)
    for name, binding in deeds["operations"].items():
        entity = services["operations"][name]["entity"]
        assert binding["class"] == deeds["concepts"][entity]["class"]
        pair = binding["deed"], binding["class"]
        assert pair in tables["applying"]
        marks = {m for m in ("milding", "lastingly") if pair in tables[m]}
        assert marks == POLICY[name], (name, pair, marks)


# What she may do to an automation on her own: her routines' consent policy (the maintainer, 2026-12-06,
# nina-narratives 7f7f20e: keeping, turning off and running one are mild; forgetting one is lasting, on the person's
# consent), which an HA automation shares as an automation_definition. Making or rewriting one is never hers. A change
# to her marks for these deeds fails here, and is a decision, not an update of this table.
POLICY = {"create": set(), "update": set(), "enable": {"milding"}, "disable": {"milding"}, "delete": {"lastingly"}}


def test_each_domains_port():
    """Its rows are its port.llp's, and its port fits its card and its rules."""
    for folder in sorted(p.parent for p in (ROOT / "domains").glob("*/port.llp")):
        assert (folder / "port.rows").read_text() == ports.compiled(folder), folder.name
        assert ports.check(ports.read(folder), folder) == [], folder.name


def test_a_kind_with_no_is_a_is_refused(tmp_path):
    """CONTROL for the typed ports (plugin-writing 4c): a device type of the plugin's with no class of hers is refused
    by the compiler, never guessed. The air port with its heater's is_a taken out does not compile."""
    folder = tmp_path / "air"
    shutil.copytree(ROOT / "domains" / "air", folder, ignore=shutil.ignore_patterns("build"))
    llp = folder / "port.llp"
    text = llp.read_text()
    assert "is_a(X, heating) :- X : ha_heater.\n" in text
    llp.write_text(text.replace("is_a(X, heating) :- X : ha_heater.\n", ""))
    try:
        ports.compiled(folder)
    except BaseException as e:   # noqa: BLE001 (the compiler's refusal, as ports.compiled raises it)
        assert "ha_heater" in str(e) and "is_a" in str(e), e
    else:
        raise AssertionError("a kind with no is_a compiled")
