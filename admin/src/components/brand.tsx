import wordmark from '../../../backend/assets/droptracker-escuro.svg'
import symbol from '../../../backend/assets/droptracker-simbolo.svg'

export function Brand() {
  return <div className="brand">
    <span className="brand-name"><img className="brand-wordmark" src={wordmark} alt="DropTracker" width={156} height={38} /><small>Central de operações</small></span>
    <img className="brand-symbol" src={symbol} alt="DropTracker" width={38} height={28} />
  </div>
}
