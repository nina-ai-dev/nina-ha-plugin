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


def test_automation_configuration_bridge(tmp_path):
    services = yaml.safe_load((ROOT / "ontology/services.yaml").read_text())
    bridge = yaml.safe_load((ROOT / "ontology/bridge.yaml").read_text())
    entities = services["entities"]
    for entity in entities.values():
        assert set(entity.get("links", {}).values()) <= entities.keys()
    for operation in services["operations"].values():
        assert operation["entity"] in entities
    writes = {k for k, op in services["operations"].items() if op["effect"] != "read"}
    assert writes == bridge["operations"].keys()
    catalog = shutil.copytree(NINA, tmp_path / "ontology", symlinks=True)
    bwd, _ = check.schema(catalog)
    tables, errors = check.extents(catalog, ["classes", "activity", "qualities", "evidence"], ["applying", "within", "milding", "lastingly"], bwd)
    assert not errors
    for entity in entities.values():
        if "class" in entity:
            assert (entity["class"], "thing") in tables["within"]
    for name, binding in bridge["operations"].items():
        entity = services["operations"][name]["entity"]
        assert binding["class"] == bridge["concepts"][entity]["class"]
        pair = binding["deed"], binding["class"]
        assert pair in tables["applying"]
        assert pair not in tables["milding"] | tables["lastingly"]
