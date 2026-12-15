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
    tables, errors = check.extents(catalog, ["classes", "activity", "qualities", "evidence"], ["applying", "within", "milding", "lastingly"], bwd)
    assert not errors
    for entity in entities.values():
        if "class" in entity:
            assert (entity["class"], "thing") in tables["within"]
    for name, binding in deeds["operations"].items():
        entity = services["operations"][name]["entity"]
        assert binding["class"] == deeds["concepts"][entity]["class"]
        pair = binding["deed"], binding["class"]
        assert pair in tables["applying"]
        assert pair not in tables["milding"] | tables["lastingly"]


def test_each_domains_port():
    """Its rows are its port.llp's, and its port fits its card and its rules."""
    for folder in sorted(p.parent for p in (ROOT / "domains").glob("*/port.llp")):
        assert (folder / "port.rows").read_text() == ports.compiled(folder), folder.name
        assert ports.check(ports.read(folder), folder) == [], folder.name
