package canvas

// 描边轮廓常由直线和圆角交替组成。扫描线已按子路径拆分输入，
// 顺序展开圆角，避免 replace 在每个圆角后复制整段剩余路径。
func flattenSweepPath(p *Path, tolerance float64) *Path {
	var out, arc Path
	afterArc := false
	for i := 0; i < len(p.d); {
		d := p.d[i:]
		cmd := d[0]
		n := cmdLen(cmd)
		switch cmd {
		case ArcToCmd:
			// 连续圆弧在 Join 时会重新校正半径，交给通用实现。
			if afterArc || i == 0 || !Equal(d[1], d[2]) {
				return p.Flatten(tolerance)
			}
			if out.d == nil {
				out.d = make([]float64, i, len(p.d))
				copy(out.d, p.d[:i])
			}
			large, sweep := toArcFlags(d[4])
			end := Point{d[5], d[6]}
			arc.d = arc.d[:0]
			flattenCircleArcTo(&arc, out.Pos(), d[1], d[2], d[3], large, sweep, end, tolerance)
			// 与 Join 一样，仅对连接处的第一条直线执行共线合并。
			if !arc.Empty() {
				out.LineTo(arc.d[5], arc.d[6])
				out.d = append(out.d, arc.d[8:]...)
			}
			out.LineTo(end.X, end.Y)
		case MoveToCmd:
			if i != 0 {
				return p.Flatten(tolerance)
			}
		case LineToCmd, CloseCmd:
			if afterArc {
				if cmd == CloseCmd {
					out.Close()
				} else {
					out.LineTo(d[1], d[2])
				}
			} else if out.d != nil {
				out.d = append(out.d, d[:n]...)
			}
		default:
			return p.Flatten(tolerance)
		}
		afterArc = cmd == ArcToCmd
		i += n
	}
	if out.d == nil {
		return p
	}
	return &out
}
