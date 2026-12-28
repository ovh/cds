import { GraphNode } from './graph.model';

describe('GraphNode.generateMatrixOptions', () => {
    it('lists every combination of a matrix', () => {
        const options = GraphNode.generateMatrixOptions({ os: ['linux', 'darwin'], arch: ['amd64', 'arm64'] });
        expect(options.length).toBe(4);
    });

    it('lists nothing while the matrix is still an expression', () => {
        const matrix: any = { service: '${{ fromJSON(needs.list.outputs.services) }}', region: ['eu'] };
        expect(GraphNode.generateMatrixOptions(matrix)).toEqual([]);
    });
});
