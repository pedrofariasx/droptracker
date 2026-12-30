import { flexRender, getCoreRowModel, useReactTable } from '@tanstack/react-table'
import type { ColumnDef } from '@tanstack/react-table'
import { Empty, Pagination } from './shared'
import type { Page } from '../services/api'

export function DataTable<T>({ data, columns, change, empty }: { data: Page<T>; columns: ColumnDef<T>[]; change: (n: number) => void; empty: string }) {
  const table = useReactTable({ columns, data: data.items, getCoreRowModel: getCoreRowModel(), manualPagination: true, rowCount: data.total })
  return <>{data.items.length ? <div className="table-scroll" tabIndex={0} role="region" aria-label="Resultados"><table><thead>{table.getHeaderGroups().map((group) => <tr key={group.id}>{group.headers.map((h) => <th scope="col" key={h.id}>{flexRender(h.column.columnDef.header, h.getContext())}</th>)}</tr>)}</thead><tbody>{table.getRowModel().rows.map((row) => <tr key={row.id}>{row.getVisibleCells().map((cell) => <td key={cell.id}>{flexRender(cell.column.columnDef.cell, cell.getContext())}</td>)}</tr>)}</tbody></table></div> : <Empty title="Nenhum registro encontrado" text={empty} />}<Pagination data={data} change={change} /></>
}
