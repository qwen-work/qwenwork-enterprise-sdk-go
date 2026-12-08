import hashlib, json, unittest
from pathlib import Path
ROOT = Path(__file__).resolve().parents[1]

class Contract(unittest.TestCase):

    def test_snapshot_integrity(self):
        baseline = json.loads((ROOT / 'openapi/baseline.json').read_text())
        for path, digest in baseline['sha256'].items():
            with self.subTest(path=path):
                self.assertEqual(hashlib.sha256((ROOT / path).read_bytes()).hexdigest(), digest)

    def test_all_operations_match_authoritative_projection(self):
        ops = json.loads((ROOT / 'openapi/operations.json').read_text())
        selected = json.loads((ROOT / 'openapi/selection.json').read_text())
        models = json.loads((ROOT / 'openapi/normalized.json').read_text())
        self.assertEqual(len(ops), 341)
        self.assertEqual({(x['source'], x['operationId'], x['path'], x['method']) for x in ops}, {(x['source'], x['operationId'], x['path'], x['method']) for x in selected})
        for op in ops:
            with self.subTest(operation=op['operationId']):
                item = models[op['source']]['paths'][op['path']]
                raw = item[op['method'].lower()]
                self.assertEqual(raw['operationId'], op['operationId'])
                self.assertEqual({p['name'] for p in item.get('parameters', []) + raw.get('parameters', []) if p.get('in') == 'path'}, set(op['pathParams']))
                self.assertEqual(bool(raw.get('requestBody', {}).get('required')), op['bodyRequired'])
                if op['idempotency'] == 'none' and op['method'] in ('POST', 'PATCH', 'DELETE', 'PUT') and op['retry']:
                    self.assertIn(op['operationId'], ['appPreflightManagedAgent', 'openAPIBatchUserQuotas', 'app-post-artifacts-accesses-batch-get', 'app-post-artifacts-favorites-batch-get', 'app-post-artifacts-thumbnails-batch-get', 'appCompleteDriveDirectUpload'])
if __name__ == '__main__':
    unittest.main()
